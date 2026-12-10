// Public score entry, shared by public/match-score-page (full page) and
// public/match-score-form (htmx partial). Re-executed on every swap, so no
// top-level const/let. Translations come from data-* attributes on the form.
//
// A "decider" set (beyond the guaranteed minimum of ceil(bestOf/2) sets) only
// makes sense once the previous sets are tied with neither side one set away
// from having already won the match — e.g. Bo3's 3rd set stays disabled until
// the first two sets are split 1-1, not enterable after a 2-0 sweep. Rows stay
// visible (just grayed out) rather than hidden, so players can see up front
// how many sets the match could go to.
//
// A set only counts as "complete" once it actually satisfies the stage's win
// condition (reach the points target, win by the configured margin) — the
// same rule the backend uses to decide set winners — not just "whichever
// number is higher". An entered-but-invalid set (e.g. 5-3) blocks submission
// and is shown with an error instead of being silently treated as a win.
function isValidPublicSet(a, b, pointsToWin, margin) {
    if (isNaN(a) || isNaN(b)) return null;
    return (a >= pointsToWin || b >= pointsToWin) && Math.abs(a - b) >= margin;
}

function updatePublicSetVisibility() {
    const form = document.getElementById('public-score-form');
    const container = document.getElementById('public-score-sets');
    if (!container || !form) return;
    const pointsToWin = parseInt(form.dataset.pointsToWin) || 11;
    const margin = parseInt(form.dataset.pointsMargin) || 2;
    const rows = container.querySelectorAll('.set-row');
    const target = Math.ceil(rows.length / 2);

    let winsA = 0, winsB = 0;
    let priorComplete = true;
    let hasInvalidSet = false;

    rows.forEach((row, idx) => {
        const inputs = row.querySelectorAll('input');
        const [inputA, inputB] = inputs;
        const eligible = idx < target || (priorComplete && winsA < target && winsB < target);

        row.classList.toggle('opacity-30', !eligible);
        row.classList.toggle('pointer-events-none', !eligible);
        inputs.forEach(input => {
            input.disabled = !eligible;
            if (!eligible) input.value = '';
        });

        const a = parseInt(inputA.value);
        const b = parseInt(inputB.value);
        const valid = isValidPublicSet(a, b, pointsToWin, margin);
        inputs.forEach(input => {
            input.classList.toggle('border-red-500', valid === false);
            input.setAttribute('aria-invalid', valid === false);
            if (valid === false) input.setAttribute('aria-describedby', 'public-score-set-error');
            else input.removeAttribute('aria-describedby');
        });

        if (valid === true) {
            if (a > b) winsA++;
            else if (b > a) winsB++;
        } else {
            priorComplete = false;
            if (valid === false) hasInvalidSet = true;
        }
    });

    const errorEl = document.getElementById('public-score-set-error');
    if (hasInvalidSet) {
        errorEl.textContent = form.dataset.invalidSet.replace('{points}', pointsToWin).replace('{margin}', margin);
    }
    errorEl.classList.toggle('hidden', !hasInvalidSet);
    document.getElementById('public-score-submit-btn').disabled = hasInvalidSet;

    return !hasInvalidSet;
}

// Forfeit (modal form only): fill 11-0 for only the sets needed to win (same as
// the admin form), flag the submission, and go through the normal confirm modal.
// Editing any score afterwards drops the flag so a hand-typed result is never a
// forfeit.
function applyPublicForfeit(forfeitingTeam) {
    const form = document.getElementById('public-score-form');
    const rowsA = form.querySelectorAll('input[name="scores[]_a"]');
    const rowsB = form.querySelectorAll('input[name="scores[]_b"]');
    const setsToWin = Math.ceil((rowsA.length + 1) / 2);
    for (let i = 0; i < rowsA.length; i++) {
        const fill = i < setsToWin;
        rowsA[i].value = fill ? (forfeitingTeam === 'A' ? '0' : '11') : '';
        rowsB[i].value = fill ? (forfeitingTeam === 'A' ? '11' : '0') : '';
    }
    let flag = form.querySelector('input[name="forfeit"]');
    if (!flag) {
        flag = document.createElement('input');
        flag.type = 'hidden';
        flag.name = 'forfeit';
        form.appendChild(flag);
    }
    flag.value = 'true';
    updatePublicSetVisibility();
    form.requestSubmit();
}

document.getElementById('public-score-sets').addEventListener('input', function() {
    document.querySelector('#public-score-form input[name="forfeit"]')?.remove();
    updatePublicSetVisibility();
});
updatePublicSetVisibility();

document.getElementById('public-score-form').addEventListener('submit', function(e) {
    e.preventDefault();
    if (!updatePublicSetVisibility()) {
        this.querySelector('[aria-invalid="true"]')?.focus();
        return;
    }

    let setsA = 0, setsB = 0, hasScores = false;
    this.querySelectorAll('.set-row').forEach(row => {
        const [a, b] = Array.from(row.querySelectorAll('input'), input => parseInt(input.value));
        if (!isNaN(a) && !isNaN(b)) {
            hasScores = true;
            if (a > b) setsA++;
            else if (b > a) setsB++;
        }
    });

    if (!hasScores) {
        htmx.trigger(this, 'confirmed');
        return;
    }

    const { playerA, playerB, sure, wins, over, tie } = this.dataset;
    // DOM nodes, not markup: the names are whatever players typed.
    const span = (text, className) => Object.assign(document.createElement('span'), { textContent: text, className });
    const name = p => span(p, 'text-white font-bold');
    const result = (winner, loser, won, lost) =>
        [name(winner), ` ${wins} `, span(`${won} - ${lost}`, 'text-green-400 font-black'), ` ${over} `, name(loser)];

    document.getElementById('custom-confirm-msg').replaceChildren(sure + '\n\n', ...(
        setsA > setsB ? result(playerA, playerB, setsA, setsB)
        : setsB > setsA ? result(playerB, playerA, setsB, setsA)
        : [`${tie} `, span(`${setsA} - ${setsB}`, 'text-yellow-400 font-black')]));
    document.getElementById('custom-confirm-modal').showModal();
});
