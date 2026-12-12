// Backoff for the hx-ws extension's reconnects. The extension resets its own
// attempt counter every time a socket opens, so a socket that opens and is
// closed again at once is retried every ~500ms forever. Here a socket that
// lived under 5s doubles the delay of the next try (up to 30s); a socket that
// stayed up puts it back to 500ms.
(() => {
    const BASE = 500, MAX = 30000, STABLE_MS = 5000;
    document.addEventListener('htmx:ws:after:connection', (e) => {
        e.detail.connection._openedAt = Date.now();
    });
    document.addEventListener('htmx:ws:close', (e) => {
        const { connection, reason } = e.detail;
        if (!connection || reason !== 'closed') return;
        const lived = connection._openedAt ? Date.now() - connection._openedAt : 0;
        connection._openedAt = 0;
        const cfg = connection.config;
        cfg.reconnectDelay = lived >= STABLE_MS ? BASE : Math.min(MAX, (Number(cfg.reconnectDelay) || BASE) * 2);
    });
})();
