// Live pages: WebSocket messages, match announcements, rest countdowns and
// TV auto-scroll. The guard keeps listeners and intervals single.
(function () {
    if (window.liveLoaded) return;
    window.liveLoaded = true;

    // ── WebSocket ─────────────────────────────────────────────────────────
    // Each JSON message becomes a <body> event named after data.tournament, so
    // containers reload with hx-trigger="score_updated from:body".
    document.addEventListener('htmx:ws:before:message:incoming', async e => {
        let data;
        try { data = await e.detail.message.json(); } catch { return; } // HTML out-of-band swap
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
    document.addEventListener('htmx:ws:after:connection', () => showStatus('live'));
    document.addEventListener('htmx:ws:close', () => showStatus('reconnecting'));
    document.addEventListener('htmx:ws:error', () => showStatus('reconnecting'));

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

    // The announcements are Spanish; only the button's label follows the page language.
    const synth = window.speechSynthesis;
    const VOICE_KEY = 'voice-enabled';
    let voiceOn = true;
    try { voiceOn = localStorage.getItem(VOICE_KEY) !== '0'; } catch (e) {}

    // Voices arrive after the page loads, so pick again whenever the list changes,
    // preferring the neural/online ones, which sound far less robotic.
    let voice = null;
    function pickVoice() {
        const score = v =>
            (/natural|neural|online/i.test(v.name) ? 8 : 0) +
            (/google|premium|enhanced|siri/i.test(v.name) ? 4 : 0) +
            (/-(mx|419|us|la)$/i.test(v.lang) ? 2 : 0) +
            (v.localService ? 1 : 0);
        voice = synth.getVoices()
            .filter(v => v.lang.toLowerCase().startsWith('es'))
            .sort((a, b) => score(b) - score(a))[0] || null;
    }
    if (synth) {
        pickVoice();
        synth.onvoiceschanged = pickVoice;
    }

    // One audio context for every chime; a new one per announcement runs into the browser's limit.
    let audioCtx;
    function chime() {
        try {
            audioCtx = audioCtx || new (window.AudioContext || window.webkitAudioContext)();
            audioCtx.resume();
            [[784, 0], [988, 0.22]].forEach(([freq, at]) => {
                const t = audioCtx.currentTime + at;
                const osc = audioCtx.createOscillator();
                const gain = audioCtx.createGain();
                osc.type = 'sine';
                osc.frequency.value = freq;
                gain.gain.setValueAtTime(0.0001, t);
                gain.gain.exponentialRampToValueAtTime(0.25, t + 0.02);
                gain.gain.exponentialRampToValueAtTime(0.0001, t + 0.45);
                osc.connect(gain).connect(audioCtx.destination);
                osc.start(t);
                osc.stop(t + 0.5);
            });
        } catch (e) {}
    }

    // Chime, then the text `times` times with a pause between. A newer
    // announcement replaces an older one, including its pending repeats.
    let announcement = 0;
    function speak(text, times) {
        if (!synth || !voiceOn) return;
        const id = ++announcement;
        synth.cancel();
        chime();
        const say = i => {
            if (id !== announcement || i >= times) return;
            const u = new SpeechSynthesisUtterance(text);
            u.lang = voice ? voice.lang : 'es-MX';
            if (voice) u.voice = voice;
            u.rate = 0.92;
            u.onend = () => setTimeout(() => say(i + 1), 900);
            synth.speak(u);
        };
        setTimeout(() => say(0), 700);
    }

    // Players first, then the table; commas give the voice its pauses.
    function announceMatch(playerA, playerB, table, stage, division) {
        const parts = [`${playerA}, contra ${playerB}.`];
        if (table && table.trim() !== '') parts.push(`Mesa ${table}.`);
        if (STAGE_LABELS_ES[stage]) parts.push(`${STAGE_LABELS_ES[stage]}.`);
        if (division && division.trim() !== '') parts.push(`${division}.`);
        speak(parts.join(' '), 2);
    }

    function announceGroupFinished() {
        speak('Atención. La fase de grupos ha finalizado. Por favor, prepárense para la fase eliminatoria.', 3);
    }

    // A button on every page that loads this script: turns the spoken
    // announcements on or off, and its click is the interaction browsers
    // require before they allow any sound.
    function mountVoiceToggle() {
        if (!synth || document.getElementById('voice-toggle')) return;
        const es = document.documentElement.lang === 'es';
        const btn = document.createElement('button');
        btn.id = 'voice-toggle';
        btn.type = 'button';
        btn.style.cssText = 'position:fixed;bottom:1rem;left:1rem;z-index:60;padding:.5rem .9rem;border-radius:9999px;' +
            'border:1px solid rgba(255,255,255,.2);background:rgba(0,0,0,.65);color:#fff;font:700 11px sans-serif;' +
            'letter-spacing:.1em;text-transform:uppercase;cursor:pointer;opacity:.85';
        const render = () => {
            btn.textContent = (voiceOn ? '🔊 ' : '🔇 ') + (es ? 'Voz' : 'Voice');
            btn.setAttribute('aria-pressed', voiceOn);
            btn.title = es ? (voiceOn ? 'Desactivar anuncios por voz' : 'Activar anuncios por voz')
                           : (voiceOn ? 'Turn spoken announcements off' : 'Turn spoken announcements on');
        };
        btn.addEventListener('click', () => {
            voiceOn = !voiceOn;
            try { localStorage.setItem(VOICE_KEY, voiceOn ? '1' : '0'); } catch (e) {}
            render();
            if (voiceOn) speak('Voz activada.', 1); else synth.cancel();
        });
        render();
        document.body.appendChild(btn);
    }
    if (document.body) mountVoiceToggle(); else document.addEventListener('DOMContentLoaded', mountVoiceToggle);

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
