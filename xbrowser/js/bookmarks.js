/* ============ 书签：书签栏 + 编辑弹窗 ============ */
(function (global) {
  let barEl = null;
  let modalEl = null;
  let titleInput = null;
  let urlInput = null;
  let saveBtn = null;
  let currentUrl = null; // 弹窗正在编辑的 url（新增时为 null）
  let openTab = null;
  let onOpen = null;
  let onClose = null;

  function init({ bar, modal, callbacks }) {
    barEl = bar;
    modalEl = modal;
    titleInput = modal.querySelector('#bmTitle');
    urlInput = modal.querySelector('#bmUrl');
    saveBtn = modal.querySelector('#bmSave');
    openTab = callbacks.openTab;
    onOpen = callbacks.onOpen;
    onClose = callbacks.onClose;

    modal.querySelectorAll('#bmCancel, #bmCancel2').forEach((btn) =>
      btn.addEventListener('click', closeDialog)
    );
    saveBtn.addEventListener('click', onSave);
    modalEl.addEventListener('click', (e) => {
      if (e.target === modalEl) closeDialog();
    });
    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') closeDialog();
    });
  }

  async function refresh() {
    const list = await BrowserDB.getAll('bookmarks');
    list.sort((a, b) => (b.time || 0) - (a.time || 0));
    barEl.innerHTML = '';

    if (!list.length) {
      const empty = document.createElement('span');
      empty.className = 'bookmark-empty';
      empty.textContent = '暂无书签，点击 ★ 添加当前页面';
      barEl.appendChild(empty);
      return;
    }

    list.forEach((b) => {
      const item = document.createElement('span');
      item.className = 'bookmark-item';
      item.title = b.url;

      const title = document.createElement('span');
      title.className = 'b-title';
      title.textContent = b.title || b.url;

      const del = document.createElement('span');
      del.className = 'del';
      del.textContent = '×';
      del.title = '删除书签';

      item.appendChild(title);
      item.appendChild(del);

      item.addEventListener('click', (e) => {
        if (e.target === del) {
          BrowserDB.del('bookmarks', b.url).then(refresh);
        } else {
          openTab && openTab(b.url);
        }
      });

      // 双击标题进入编辑
      title.addEventListener('dblclick', () => openDialog(b));

      barEl.appendChild(item);
    });
  }

  // preset: { title, url }；不传则取当前弹窗为空
  function openDialog(preset) {
    currentUrl = preset ? preset.url : null;
    titleInput.value = preset ? preset.title || '' : '';
    urlInput.value = preset ? preset.url || '' : '';
    modalEl.classList.add('open');
    titleInput.focus();
    onOpen && onOpen();
  }

  function closeDialog() {
    if (!modalEl.classList.contains('open')) return;
    modalEl.classList.remove('open');
    currentUrl = null;
    onClose && onClose();
  }

  async function onSave() {
    const title = titleInput.value.trim();
    let url = urlInput.value.trim();
    if (!url) return;
    if (!/^https?:\/\//i.test(url)) url = 'https://' + url;

    // 编辑已有书签时，若 URL 被改动，先删除旧记录
    if (currentUrl && currentUrl !== url) {
      await BrowserDB.del('bookmarks', currentUrl);
    }

    await BrowserDB.put('bookmarks', {
      title: title || url,
      url,
      time: Date.now(),
    });
    closeDialog();
    refresh();
  }

  global.Bookmarks = { init, refresh, openDialog, closeDialog };
})(window);
//（注：内容由AI生成）
