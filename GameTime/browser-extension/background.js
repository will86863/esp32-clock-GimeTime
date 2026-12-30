const BRIDGE_URL = 'http://127.0.0.1:17580/api/browser-media';

let activeTabId = null;
let lastState = null;

function detectBrowserName() {
  const ua = navigator.userAgent || '';
  if (ua.includes('Edg/')) return 'Edge';
  if (ua.includes('Brave')) return 'Brave';
  if (ua.includes('Firefox')) return 'Firefox';
  return 'Chrome';
}

async function isEnabled() {
  try {
    const st = await chrome.storage.local.get(['bridgeEnabled']);
    return st.bridgeEnabled !== false;
  } catch {
    return true;
  }
}

async function pushToGameTime(payload) {
  if (!(await isEnabled())) {
    payload = { playing: false };
  }
  try {
    await fetch(BRIDGE_URL, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        'X-GameTime-Bridge': '1',
      },
      body: JSON.stringify({
        ...payload,
        browser: detectBrowserName(),
      }),
    });
  } catch {
    // 本机 GameTime 未启动时静默忽略
  }
}

chrome.runtime.onMessage.addListener((msg, sender, sendResponse) => {
  if (msg?.type === 'GT_VIDEO_UPDATE') {
    const tabId = sender?.tab?.id ?? null;
    if (msg.payload?.playing) {
      activeTabId = tabId;
      lastState = { ...msg.payload, updatedAt: Date.now() };
      void pushToGameTime(msg.payload);
    } else if (activeTabId === null || activeTabId === tabId) {
      activeTabId = null;
      lastState = null;
      void pushToGameTime({ playing: false });
    }
    sendResponse({ ok: true });
    return true;
  }

  if (msg?.type === 'GT_GET_STATUS') {
    fetch('http://127.0.0.1:17580/api/ping', {
      headers: { 'X-GameTime-Bridge': '1' },
    })
      .then((r) => r.json())
      .then((info) => sendResponse({ connected: Boolean(info?.ok), version: info?.version, lastState }))
      .catch(() => sendResponse({ connected: false, lastState }));
    return true;
  }
});

chrome.tabs.onRemoved.addListener((tabId) => {
  if (tabId === activeTabId) {
    activeTabId = null;
    lastState = null;
    void pushToGameTime({ playing: false });
  }
});
