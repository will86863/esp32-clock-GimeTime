const connEl = document.getElementById('conn');
const nowEl = document.getElementById('now');
const toggleEl = document.getElementById('toggle');

chrome.storage.local.get(['bridgeEnabled']).then((st) => {
  toggleEl.checked = st.bridgeEnabled !== false;
});

toggleEl.addEventListener('change', () => {
  chrome.storage.local.set({ bridgeEnabled: toggleEl.checked });
});

chrome.runtime.sendMessage({ type: 'GT_GET_STATUS' }, (res) => {
  if (res?.connected) {
    connEl.textContent = `已连接 v${res.version || '1.4'}`;
    connEl.className = 'badge ok';
  } else {
    connEl.textContent = 'GameTime 未运行';
    connEl.className = 'badge off';
  }
  if (res?.lastState?.playing && res.lastState.title) {
    nowEl.textContent = `[${res.lastState.site || '视频'}] ${res.lastState.title}`;
  } else {
    nowEl.textContent = '当前无播放中的视频';
  }
});
