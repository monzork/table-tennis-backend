// Web push: service worker, permission request and the prompt banner.
// Translated strings are data-* attributes on #push-prompt-banner.
// Load from <head> so boosted body swaps do not run it again.

function pushText() {
    return document.getElementById('push-prompt-banner').dataset;
}

function urlBase64ToUint8Array(base64String) {
    const padding = '='.repeat((4 - base64String.length % 4) % 4);
    const base64 = (base64String + padding).replace(/-/g, '+').replace(/_/g, '/');
    return Uint8Array.from(window.atob(base64), c => c.charCodeAt(0));
}

async function subscribeToPush(registration) {
    try {
        const res = await fetch('/api/vapid-public-key');
        if (!res.ok) throw new Error('vapid key: HTTP ' + res.status);
        const vapidPublicKey = await res.text();

        const subscription = await registration.pushManager.subscribe({
            userVisibleOnly: true,
            applicationServerKey: urlBase64ToUint8Array(vapidPublicKey)
        });

        const saved = await fetch('/api/notifications/subscribe', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(subscription)
        });
        if (!saved.ok) throw new Error('subscribe: HTTP ' + saved.status);
    } catch (e) {
        console.error('Push subscription failed:', e);
        appAlert(pushText().failed + e.message);
    }
}

async function requestPushPermission() {
    if (!('Notification' in window)) {
        appAlert(pushText().notSupported);
        return;
    }
    if (Notification.permission === 'granted') {
        appAlert(pushText().alreadyEnabled);
        subscribeToPush(await navigator.serviceWorker.ready);
        return;
    }
    if (Notification.permission === 'denied') {
        appAlert(pushText().blocked);
        return;
    }
    try {
        if (await Notification.requestPermission() === 'granted') {
            subscribeToPush(await navigator.serviceWorker.ready);
            appAlert(pushText().enabled);
        } else {
            appAlert(pushText().denied);
        }
    } catch (e) {
        console.error('Error requesting permission:', e);
        appAlert(pushText().failed + e.message);
    }
}

function hidePushPrompt() {
    const banner = document.getElementById('push-prompt-banner');
    if (!banner) return;
    banner.classList.add('translate-y-[150%]');
    setTimeout(() => banner.classList.add('hidden'), 500);
}

function dismissPushPrompt() {
    localStorage.setItem('pushPromptDismissed', 'true');
    hidePushPrompt();
}

async function acceptPushPrompt() {
    hidePushPrompt();
    await requestPushPermission();
    localStorage.setItem('pushPromptDismissed', 'true');
}

window.addEventListener('load', () => {
    if ('serviceWorker' in navigator) {
        // Scope '/' needs the server to send "Service-Worker-Allowed: /" for
        // /static/sw.js; without it, fall back to the default /static/ scope.
        navigator.serviceWorker.register('/static/sw.js', { scope: '/' })
            .catch(() => navigator.serviceWorker.register('/static/sw.js'))
            .then(reg => {
            // Subscribe if permission is already granted
            if ('Notification' in window && Notification.permission === 'granted') {
                reg.pushManager.getSubscription().then(sub => {
                    if (!sub) subscribeToPush(reg);
                });
            }
        }).catch(err => console.error('Service worker registration failed (push notifications and offline cache unavailable):', err));
    }

    if (localStorage.getItem('pushPromptDismissed')) return;
    const isIOS = /iPad|iPhone|iPod/.test(navigator.userAgent) && !window.MSStream;
    const isStandalone = window.matchMedia('(display-mode: standalone)').matches || window.navigator.standalone === true;

    setTimeout(() => {
        const banner = document.getElementById('push-prompt-banner');
        if (!banner) return;

        if (isIOS && !isStandalone) {
            const text = pushText();
            document.getElementById('push-prompt-title').innerText = text.iosTitle;
            document.getElementById('push-prompt-desc').innerHTML = text.iosDesc; // our own translation, contains markup
            const actions = document.getElementById('push-prompt-actions');
            actions.innerHTML = '<button onclick="dismissPushPrompt()" class="flex-1 px-4 py-2 bg-blue-500 hover:bg-blue-600 text-white text-xs font-bold uppercase tracking-wider rounded-xl transition-colors"></button>';
            actions.firstChild.textContent = text.gotIt;
        } else if (!('Notification' in window) || Notification.permission !== 'default') {
            return;
        }
        banner.classList.remove('hidden');
        setTimeout(() => banner.classList.remove('translate-y-[150%]'), 50);
    }, 2000);
});
