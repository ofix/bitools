/* ============ 浏览历史：下拉面板（可滚动） ============ */
(function (global) {
  let panelEl = null;
  let listEl = null;
  let clearBtn = null;
  let closeBtn = null;
  let toggleBtn = null;
  let openTab = null;
  let onOpen = null;
  let onClose = null;

  function init({ panel, list, toggle, clearBtnEl, closeBtnEl, callbacks }) {
    panelEl = panel;
    listEl = list;
    toggleBtn = toggle;
    clearBtn = clearBtnEl;
    closeBtn = closeBtnEl;
    openTab = callbacks.openTab;
    onOpen = callbacks.onOpen;
    onClose = callbacks.onClose;

    toggleBtn.addEventListener('click', (e) => {
      e.stopPropagation();
      toggle();
    });
    clearBtn.addEventListener('click', async () => {
      await BrowserDB.clear('history');
      render([]);
    });
    closeBtn.addEventListener('click', close);

    // 点击面板外部关闭
    document.addEventListener('click', (e) => {
      if (panelEl.classList.contains('open') &&
          !panelEl.contains(e.target) &&
          e.target !== toggleBtn) {
        close();
      }
    });
  }

  function toggle() {
    if (panelEl.classList.contains('open')) {
      close();
    } else {
      open();
    }
  }

  async function open() {
    const list = await BrowserDB.getAll('history');
    list.sort((a, b) => (b.time || 0) - (a.time || 0));
    render(list);
    panelEl.classList.add('open');
    onOpen && onOpen();
  }

  function close() {
    if (!panelEl.classList.contains('open')) return;
    panelEl.classList.remove('open');
    onClose && onClose();
  }

  function render(list) {
    listEl.innerHTML = '';
    if (!list.length) {
      const empty = document.createElement('div');
      empty.className = 'panel-empty';
      empty.textContent = '暂无浏览记录';
      listEl.appendChild(empty);
      return;
    }

    list.forEach((h) => {
      const item = document.createElement('div');
      item.className = 'h-item';

      const meta = document.createElement('div');
      meta.className = 'meta';

      const title = document.createElement('div');
      title.className = 'h-title';
      title.textContent = h.title || h.url;

      const url = document.createElement('div');
      url.className = 'h-url';
      url.textContent = h.url;

      meta.appendChild(title);
      meta.appendChild(url);

      const del = document.createElement('span');
      del.className = 'del';
      del.textContent = '×';
      del.title = '删除该条记录';

      item.appendChild(meta);
      item.appendChild(del);

      item.addEventListener('click', (e) => {
        if (e.target === del) {
          BrowserDB.del('history', h.url).then(() => item.remove());
        } else {
          openTab && openTab(h.url);
          close();
        }
      });

      listEl.appendChild(item);
    });
  }

  // 页面导航时写入历史（同 URL 覆盖并刷新时间）
  async function record(title, url) {
    if (!url || url === 'about:blank') return;
    await BrowserDB.put('history', { title: title || url, url, time: Date.now() });
  }

  global.HistoryUI = { init, record, open, close, toggle };
})(window);
//（注：内容由AI生成）
