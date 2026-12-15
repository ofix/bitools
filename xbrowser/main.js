const {
    app,
    BrowserWindow,
    session,
    ipcMain,
    BrowserView,
    Menu,
    MenuItem,
    clipboard,
    globalShortcut,
  } = require('electron');
  const { spawn } = require('child_process');
  const path = require('path');
  const fs = require('fs');
  
  let mainWindow = null;
  let tunnelProc = null;
  let tunnelPort = null;
  let tunnelStartTimer = null;
  
  // ========= 隧道配置 =========
  const TUNNEL_TRANSPORT = 'quic'; // http2 / quic / ssh2
  const AUTO_DISCOVER = true;
  const PROTO_MODE = 'socks5';
  const DISCOVER_TIMEOUT = 5;
  const START_TUNNEL_TIMEOUT = 8000; // 启动超时，防止Promise卡住
  // ============================
  
  const tabs = [];
  let activeTabId = null;
  let tabIdSeq = 1;
  let overlayOpen = false; // 书签弹窗 / 历史面板打开时隐藏原生视图
  
  /**
   * 根据平台自动获取二进制文件名
   */
  function getTunnelBinName() {
    if (process.platform === 'win32') {
      return 'httpd.exe';
    }
    return 'httpd';
  }
  
  function getTunnelExePath() {
    const binName = getTunnelBinName();
    if (app.isPackaged) {
      return path.join(process.resourcesPath, binName);
    }
    return path.join(__dirname, binName);
  }
  
  function createWindow() {
    mainWindow = new BrowserWindow({
      width: 1280,
      height: 800,
      webPreferences: {
        // 注意：nodeIntegration + contextIsolation=false 只适合本地自用工具，对外分发有安全风险
        nodeIntegration: true,
        contextIsolation: false,
      },
    });
    mainWindow.loadFile('index.html');
    mainWindow.on('resize', layoutViews);
  }
  
  function layoutViews() {
    if (!mainWindow) return;
    const [w, h] = mainWindow.getContentSize();
    const viewY = 140;
    const viewH = Math.max(100, h - viewY);
    const active = tabs.find((t) => t.id === activeTabId);
    for (const t of tabs) {
      if (!t.view) continue;
      if (overlayOpen || !active || t.id !== active.id) {
        t.view.setBounds({ x: 0, y: 0, width: 0, height: 0 });
      } else {
        t.view.setBounds({ x: 0, y: viewY, width: w, height: viewH });
      }
    }
  }
  
  function createTab(url = 'https://www.doubao.com') {
    const tabId = tabIdSeq++;
    const view = new BrowserView({
      webPreferences: { session: session.defaultSession },
    });
    mainWindow.addBrowserView(view);
  
    const tab = { id: tabId, url, title: '加载中...', favicon: null, view };
    tabs.push(tab);
  
    view.webContents.setWindowOpenHandler((details) => {
      createTab(details.url);
      return { action: 'deny' };
    });
  
    view.webContents.on('page-favicon-updated', (_, favicons) => {
      if (favicons && favicons.length) {
        tab.favicon = favicons[0];
        sendTabUpdate();
      }
    });
  
    view.webContents.on('context-menu', (e, params) => {
      const menu = new Menu();
      if (params.linkURL) {
        menu.append(new MenuItem({ label: '在新标签打开链接', click: () => createTab(params.linkURL) }));
        menu.append(new MenuItem({ label: '复制链接地址', click: () => clipboard.writeText(params.linkURL) }));
        menu.append(new MenuItem({ type: 'separator' }));
      }
      if (params.selectionText) {
        menu.append(new MenuItem({ label: '复制', click: () => clipboard.writeText(params.selectionText) }));
        menu.append(new MenuItem({ type: 'separator' }));
      }
      menu.append(new MenuItem({ label: '后退', click: () => view.webContents.goBack() }));
      menu.append(new MenuItem({ label: '前进', click: () => view.webContents.goForward() }));
      menu.append(new MenuItem({ label: '刷新', click: () => view.webContents.reload() }));
      menu.append(new MenuItem({ type: 'separator' }));
      menu.append(new MenuItem({ label: '检查元素(F12)', click: () => view.webContents.toggleDevTools() }));
      menu.popup();
    });
  
    view.webContents.on('page-title-updated', (_, title) => {
      tab.title = title;
      sendTabUpdate();
      mainWindow.webContents.send('page-nav', { tabId, url: tab.url, title });
    });
  
    view.webContents.on('did-navigate', (_, newUrl) => {
      tab.url = newUrl;
      sendTabUpdate();
      mainWindow.webContents.send('page-nav', { tabId, url: newUrl, title: tab.title });
      if (activeTabId === tabId) mainWindow.webContents.send('active-url', newUrl);
    });
  
    view.webContents.on('did-navigate-in-page', (_, newUrl) => {
      tab.url = newUrl;
      sendTabUpdate();
      mainWindow.webContents.send('page-nav', { tabId, url: newUrl, title: tab.title });
      if (activeTabId === tabId) mainWindow.webContents.send('active-url', newUrl);
    });
  
    view.webContents.loadURL(url);
    setActiveTab(tabId);
    sendTabUpdate();
    return tabId;
  }
  
  function setActiveTab(tabId) {
    const tab = tabs.find((t) => t.id === tabId);
    if (!tab) return;
    activeTabId = tabId;
    layoutViews();
    sendTabUpdate();
    mainWindow.webContents.send('active-url', tab.url);
  }
  
  function closeTab(tabId) {
    const idx = tabs.findIndex((t) => t.id === tabId);
    if (idx === -1) return false;
    const tab = tabs[idx];
    if (tab.view) {
      mainWindow.removeBrowserView(tab.view);
      tab.view.webContents.destroy();
    }
    tabs.splice(idx, 1);
    if (activeTabId === tabId) {
      if (tabs.length > 0) {
        const next = tabs[Math.max(0, idx - 1)];
        setActiveTab(next.id);
      } else {
        activeTabId = null;
        layoutViews();
      }
    }
    sendTabUpdate();
    return true;
  }
  
  function getActiveTab() {
    return tabs.find((t) => t.id === activeTabId);
  }
  
  function sendTabUpdate() {
    if (!mainWindow) return;
    mainWindow.webContents.send(
      'tab-update',
      tabs.map((t) => ({
        id: t.id,
        title: t.title,
        url: t.url,
        favicon: t.favicon,
        active: t.id === activeTabId,
      }))
    );
  }
  
  // ---------- IPC ----------
  ipcMain.handle('new-tab', (_, url) => createTab(url || 'https://www.doubao.com'));
  ipcMain.handle('switch-tab', (_, tabId) => setActiveTab(tabId));
  ipcMain.handle('close-tab', (_, tabId) => closeTab(tabId));
  ipcMain.handle('navigate', (_, url) => {
    const tab = getActiveTab();
    if (!tab) return;
    let u = String(url || '').trim();
    if (!u) return;
    if (!/^https?:\/\//i.test(u)) u = 'https://' + u;
    tab.view.webContents.loadURL(u);
  });
  ipcMain.handle('go-back', () => { const t = getActiveTab(); if (t) t.view.webContents.goBack(); });
  ipcMain.handle('go-forward', () => { const t = getActiveTab(); if (t) t.view.webContents.goForward(); });
  ipcMain.handle('reload', () => { const t = getActiveTab(); if (t) t.view.webContents.reload(); });
  ipcMain.handle('toggle-devtools', () => { const t = getActiveTab(); if (t) t.view.webContents.toggleDevTools(); });
  
  ipcMain.handle('overlay-state', (_, open) => {
    overlayOpen = !!open;
    layoutViews();
  });
  
  ipcMain.handle('restart-tunnel', async () => {
    await stopTunnel();
    try {
      const port = await startTunnel();
      await setProxy(port);
      return { ok: true, port };
    } catch (e) {
      return { ok: false, port: null, err: String(e) };
    }
  });
  
  // ---------- 隧道进程 ----------
  async function stopTunnel() {
    return new Promise((resolve) => {
      if (!tunnelProc) return resolve();
      const proc = tunnelProc;
      tunnelProc = null;
      tunnelPort = null;
      // Windows 不支持 SIGTERM，直接 kill
      const signal = process.platform === 'win32' ? undefined : 'SIGTERM';
      proc.kill(signal);
      proc.once('close', async () => {
        await clearProxy();
        resolve();
      });
    });
  }
  
  function startTunnel() {
    return new Promise((resolve, reject) => {
      if (tunnelProc) {
        tunnelProc.kill();
        tunnelProc = null;
      }
      tunnelPort = null;
      if (tunnelStartTimer) clearTimeout(tunnelStartTimer);
  
      const args = ['-transport', TUNNEL_TRANSPORT, '-proto', PROTO_MODE];
      if (AUTO_DISCOVER) {
        args.push('-discover=true');
      } else {
        args.push('-server', '192.168.1.100:8443');
      }
  
      const exePath = getTunnelExePath();
      if (!fs.existsSync(exePath)) {
        return reject(new Error(`找不到程序：${exePath}\n确认对应平台 httpd / httpd.exe 放在资源目录`));
      }
  
      console.log('tunnel exe:', exePath, 'args:', args);
      tunnelProc = spawn(exePath, args, {
        stdio: ['ignore', 'pipe', 'pipe'],
        // Linux/macOS 如果需要执行权限，你要 chmod +x httpd，代码里没法自动提权
      });
  
      let gotPort = false;
      // 超时兜底，防止一直等端口输出卡住
      tunnelStartTimer = setTimeout(() => {
        if (!gotPort && tunnelProc) {
          tunnelProc.kill();
          tunnelProc = null;
          reject(new Error('隧道启动超时，没有收到 LISTEN_PORT'));
        }
      }, START_TUNNEL_TIMEOUT);
  
      tunnelProc.stdout.on('data', (buf) => {
        const str = buf.toString('utf8');
        console.log('[Tunnel stdout]', str.trim());
        const match = str.match(/SOCK5_LISTEN_PORT=(\d+)/);
        if (match && !gotPort) {
          gotPort = true;
          tunnelPort = parseInt(match[1], 10);
          clearTimeout(tunnelStartTimer);
          resolve(tunnelPort);
        }
      });
  
      tunnelProc.stderr.on('data', (buf) => {
        console.log('[Tunnel Err]', buf.toString('utf8').trim());
      });
  
      tunnelProc.on('close', (code) => {
        console.log('tunnel exit code:', code);
        tunnelProc = null;
        tunnelPort = null;
        clearTimeout(tunnelStartTimer);
        clearProxy();
        if (mainWindow) mainWindow.webContents.send('tunnel-status', { ok: false, port: null, err: `进程退出 code=${code}` });
      });
  
      tunnelProc.on('error', (err) => {
        console.error('spawn tunnel err', err);
        clearTimeout(tunnelStartTimer);
        tunnelProc = null;
        reject(err);
      });
    });
  }
  
  async function setProxy(port) {
    const ses = session.defaultSession;
    await ses.setProxy({
      proxyRules: `socks5://127.0.0.1:${port}`,
      proxyBypassRules: '<local>;127.0.0.1;localhost;192.168.0.0/16;10.0.0.0/8',
    });
    if (mainWindow) mainWindow.webContents.send('tunnel-status', { ok: true, port });
  }
  
  async function clearProxy() {
    await session.defaultSession.setProxy({ proxyRules: '' });
  }
  
  // ---------- 快捷键 ----------
  app.on('ready', () => {
    globalShortcut.register('Ctrl+T', () => createTab());
    globalShortcut.register('Ctrl+W', () => {
      const active = tabs.find((t) => t.id === activeTabId);
      if (active) closeTab(active.id);
    });
    globalShortcut.register('F5', () => { const t = getActiveTab(); if (t) t.view.webContents.reload(); });
    globalShortcut.register('F11', () => { if (mainWindow) mainWindow.setFullScreen(!mainWindow.isFullScreen()); });
    globalShortcut.register('F12', () => { const t = getActiveTab(); if (t) t.view.webContents.toggleDevTools(); });
  });
  
  app.on('will-quit', () => globalShortcut.unregisterAll());
  
  app.whenReady().then(async () => {
    createWindow();
    try {
      const port = await startTunnel();
      await setProxy(port);
      createTab('https://www.doubao.com');
    } catch (e) {
      console.error('隧道启动失败', e);
      if (mainWindow) mainWindow.webContents.send('tunnel-status', { ok: false, port: null, err: String(e) });
    }
  });
  
  app.on('window-all-closed', async () => {
    if (tunnelProc) {
      tunnelProc.kill();
      tunnelProc = null;
    }
    app.quit();
  });
  