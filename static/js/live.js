// Live pages: WebSocket messages, match announcements, rest countdowns and
// TV auto-scroll. The guard keeps listeners and intervals single.
(function () {
    if (window.liveLoaded) return;
    window.liveLoaded = true;

    // ── WebSocket ─────────────────────────────────────────────────────────
    // Each JSON message becomes a <body> event named after data.tournament, so
    // containers reload with hx-trigger="score_updated from:body".
    document.addEventListener('htmx:wsBeforeMessage', e => {
        let data;
        try { data = JSON.parse(e.detail.message); } catch { return; } // HTML out-of-band swap
        if (data.tournament) htmx.trigger(document.body, data.tournament, data);

        if (e.target.hasAttribute('data-announce')) {
            if (data.event === 'start_match') announceMatch(data.p1, data.p2, data.tableNumber, data.stage, data.division);
            if (data.event === 'group_stage_finished') announceGroupFinished();
        }

        // data.message holds player names: only ever set it as text.
        if (!data.message) return;
        const alertTemplate = document.getElementById('referee-alert-template');
        if (alertTemplate && data.tournament === 'referee_notification') {
            const alert = alertTemplate.content.firstElementChild.cloneNode(true);
            alert.querySelector('[data-message]').textContent = data.message;
            document.getElementById('referee-alerts-container').append(alert);
        } else if (e.target.hasAttribute('data-toasts')) {
            if (data.tournament === 'referee_notification') showToast(data.message, 'info');
            else if (data.matchStatus === 'finished') showToast(data.message, 'success');
        }
    });

    // Full class strings, so that Tailwind finds them.
    const STATUS_CLASSES = {
        'ws-status': {
            live: 'text-[9px] font-bold uppercase tracking-widest text-green-400',
            reconnecting: 'text-[9px] font-bold uppercase tracking-widest text-red-400',
        },
        'public-ws-status': {
            live: 'px-3 py-1 bg-green-500/10 border border-green-500/20 rounded-full text-[11px] uppercase tracking-widest text-green-400 font-bold',
            reconnecting: 'px-3 py-1 bg-red-500/10 border border-red-500/20 rounded-full text-[11px] uppercase tracking-widest text-red-400 font-bold',
        },
    };
    function showStatus(state) {
        for (const id in STATUS_CLASSES) {
            const el = document.getElementById(id);
            if (!el) continue;
            el.textContent = el.dataset[state];
            el.className = STATUS_CLASSES[id][state];
        }
    }
    document.addEventListener('htmx:wsOpen', () => showStatus('live'));
    document.addEventListener('htmx:wsClose', () => showStatus('reconnecting'));
    document.addEventListener('htmx:wsError', () => showStatus('reconnecting'));

    // ── Voice announcements ───────────────────────────────────────────────
    const STAGE_LABELS_ES = {
        group: 'Fase de grupos',
        r32: 'Dieciseisavos de final',
        r16: 'Octavos de final',
        quarterfinal: 'Cuartos de final',
        semifinal: 'Semifinal',
        final: 'Final',
        '3rd_place': 'Tercer lugar',
    };

    function playDing() {
        const audioCtx = new (window.AudioContext || window.webkitAudioContext)();
        const oscillator = audioCtx.createOscillator();
        const gainNode = audioCtx.createGain();
        oscillator.connect(gainNode);
        gainNode.connect(audioCtx.destination);
        oscillator.type = 'sine';
        oscillator.frequency.setValueAtTime(800, audioCtx.currentTime);
        oscillator.frequency.exponentialRampToValueAtTime(1200, audioCtx.currentTime + 0.1);
        gainNode.gain.setValueAtTime(0.5, audioCtx.currentTime);
        gainNode.gain.exponentialRampToValueAtTime(0.01, audioCtx.currentTime + 0.5);
        oscillator.start(audioCtx.currentTime);
        oscillator.stop(audioCtx.currentTime + 0.5);
    }

    function announceMatch(playerA, playerB, table, stage, division) {
        if (!('speechSynthesis' in window)) return;
        window.speechSynthesis.cancel();

        playDing();

        let text = `Partido de ${playerA} contra ${playerB}.`;
        const stageLabel = STAGE_LABELS_ES[stage];
        if (stageLabel) {
            text += ` ${stageLabel}.`;
        }
        if (division && division.trim() !== '') {
            text += ` ${division}.`;
        }
        if (table && table.trim() !== '') {
            text += ` Mesa ${table}.`;
        }

        // Repeat 2 times
        for (let i = 0; i < 2; i++) {
            const msg = new SpeechSynthesisUtterance(text);
            msg.lang = 'es-LA'; // Spanish Latin America
            msg.rate = 0.9;

            const voices = window.speechSynthesis.getVoices();
            const voice = voices.find(v => v.lang.startsWith('es-') && (v.lang.includes('LA') || v.lang.includes('MX') || v.lang.includes('US')))
                || voices.find(v => v.lang.startsWith('es'));
            if (voice) msg.voice = voice;

            window.speechSynthesis.speak(msg);
        }
    }

    function announceGroupFinished() {
        if (!('speechSynthesis' in window)) return;
        window.speechSynthesis.cancel();

        playDing();

        for (let i = 0; i < 3; i++) {
            const msg = new SpeechSynthesisUtterance("Atención, la fase de grupos ha finalizado. Por favor, prepárense para la fase eliminatoria.");
            msg.lang = 'es-LA';
            msg.rate = 0.9;
            window.speechSynthesis.speak(msg);
        }
    }

    if ('speechSynthesis' in window && speechSynthesis.onvoiceschanged !== undefined) {
        speechSynthesis.onvoiceschanged = () => {};
    }

    // Sent by the server as HX-Trigger events.
    document.addEventListener('match-started', e => {
        const d = e.detail;
        if (d) announceMatch(d.p1, d.p2, d.table, d.stage, d.division);
    });
    document.addEventListener('group-stage-finished', announceGroupFinished);

    // ── Rest countdown ────────────────────────────────────────────────────
    setInterval(() => {
        const now = new Date();
        document.querySelectorAll('.rest-countdown').forEach(el => {
            const estStart = new Date(el.dataset.time);
            if (isNaN(estStart.getTime())) return;

            const diffMs = estStart - now;
            if (diffMs > 0) {
                const mins = Math.floor(diffMs / 60000);
                const secs = Math.floor((diffMs % 60000) / 1000);
                el.innerText = `${document.documentElement.lang === 'es' ? 'DESCANSO' : 'REST'}: ${String(mins).padStart(2, '0')}:${String(secs).padStart(2, '0')}`;
                el.classList.remove('hidden');
            } else {
                el.classList.add('hidden');
            }
        });
    }, 1000);

    // ── TV auto-scroll ────────────────────────────────────────────────────
    const scrollDirs = new WeakMap();
    const scrollPositions = new WeakMap();

    setInterval(() => {
        document.querySelectorAll('.auto-scroll-container').forEach(el => {
            if (el.scrollHeight <= el.clientHeight || el.dataset.paused === 'true') return;

            const dir = scrollDirs.get(el) || 1;
            const exactPos = (scrollPositions.get(el) ?? el.scrollTop) + dir * 0.5; // Very slow, smooth scroll speed
            scrollPositions.set(el, exactPos);
            el.scrollTop = Math.floor(exactPos);

            const atEnd = dir === 1
                ? el.scrollTop + el.clientHeight >= el.scrollHeight - 1
                : el.scrollTop <= 0;
            if (atEnd) {
                scrollDirs.set(el, -dir);
                el.dataset.paused = 'true';
                setTimeout(() => { el.dataset.paused = 'false'; }, 4000); // Wait 4 seconds at each end
            }
        });
    }, 20); // 50fps smooth scrolling
})();
