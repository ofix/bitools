/* ============ 应用入口：IPC 绑定 + 模块组装 ============ */
(function () {
  const { ipcRenderer } = require('electron');

  const urlInput = document.getElementById('url');
  const tunnelStatusEl = document.getElementById('tunnelStatus');
  const tabBar = document.getElementById('tabBar');
  const newTabBtn = document.getElementById('btnNewTab');
  const bookmarkBar = document.getElementById('bookmarkBar');
  const bookmarkModal = document.getElementById('bookmarkModal');
  const historyPanel = document.getElementById('historyDropdown');
  const historyList = document.getElementById('historyList');

  // 当前活动标签的 url / title，供书签弹窗预填
  let currentUrl = '';
  let currentTitle = '';

  // 通知主进程：遮罩层打开时隐藏原生 BrowserView，避免被遮挡
  function setOverlay(open) {
    ipcRenderer.invoke('overlay-state', open).catch(() => {});
  }

  function openTab(url) {
    ipcRenderer.invoke('new-tab', url);
  }

  // ---------- 模块初始化 ----------
  BrowserDB.openDB().then(() => {
    Bookmarks.refresh();
  });

  TabsUI.init({
    tabBar,
    newTabButton: newTabBtn,
    callbacks: {
      onSwitch: (id) => ipcRenderer.invoke('switch-tab', id),
      onClose: (id) => ipcRenderer.invoke('close-tab', id),
      onNew: () => ipcRenderer.invoke('new-tab'),
    },
  });

  Bookmarks.init({
    bar: bookmarkBar,
    modal: bookmarkModal,
    callbacks: {
      openTab,
      onOpen: () => setOverlay(true),
      onClose: () => setOverlay(false),
    },
  });

  HistoryUI.init({
    panel: historyPanel,
    list: historyList,
    toggle: document.getElementById('btnHistory'),
    clearBtnEl: document.getElementById('clearHistory'),
    closeBtnEl: document.getElementById('closeHistory'),
    callbacks: {
      openTab,
      onOpen: () => setOverlay(true),
      onClose: () => setOverlay(false),
    },
  });

  // ---------- 工具栏按钮 ----------
  document.getElementById('btnBack').addEventListener('click', () => ipcRenderer.invoke('go-back'));
  document.getElementById('btnForward').addEventListener('click', () => ipcRenderer.invoke('go-forward'));
  document.getElementById('btnReload').addEventListener('click', () => ipcRenderer.invoke('reload'));

  document.getElementById('btnGo').addEventListener('click', navigate);
  urlInput.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') navigate();
  });

  function navigate() {
    let u = urlInput.value.trim();
    if (!u) return;
    if (!/^https?:\/\//i.test(u)) u = 'https://' + u;
    ipcRenderer.invoke('navigate', u);
  }

  document.getElementById('btnAddBookmark').addEventListener('click', () => {
    Bookmarks.openDialog({ title: currentTitle, url: currentUrl });
  });

  document.getElementById('btnRestartTunnel').addEventListener('click', async () => {
    const res = await ipcRenderer.invoke('restart-tunnel');
    updateStatus(res);
  });

  // ---------- 主进程推送事件 ----------
  ipcRenderer.on('tab-update', (_, tabs) => {
    TabsUI.render(tabs);
  });

  ipcRenderer.on('active-url', (_, url) => {
    currentUrl = url;
    urlInput.value = url;
  });

  ipcRenderer.on('page-nav', (_, payload) => {
    currentUrl = payload.url;
    currentTitle = payload.title;
    HistoryUI.record(payload.title, payload.url);
  });

  ipcRenderer.on('tunnel-status', (_, info) => updateStatus(info));

  function updateStatus(info) {
    if (info && info.ok) {
      tunnelStatusEl.textContent = `✅ 就绪，端口 ${info.port}`;
      tunnelStatusEl.className = 'status ok';
    } else {
      tunnelStatusEl.textContent = '❌ 隧道断开';
      tunnelStatusEl.className = 'status fail';
    }
  }
})();
//（注：内容由AI生成）
