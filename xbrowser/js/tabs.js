/* ============ 标签栏渲染（含 favicon） ============ */
(function (global) {
  const FALLBACK_ICON =
    'data:image/svg+xml;utf8,' +
    encodeURIComponent(
      '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><rect width="16" height="16" rx="3" fill="#c9cdd4"/><text x="8" y="12" font-size="10" text-anchor="middle" fill="#fff">🌐</text></svg>'
    );

  let tabBarEl = null;
  let newTabBtn = null;
  let onSwitch = null;
  let onClose = null;
  let onNew = null;

  function init({ tabBar, newTabButton, callbacks }) {
    tabBarEl = tabBar;
    newTabBtn = newTabButton;
    onSwitch = callbacks.onSwitch;
    onClose = callbacks.onClose;
    onNew = callbacks.onNew;
    newTabBtn.addEventListener('click', () => onNew && onNew());
  }

  function escapeHtml(str) {
    return String(str == null ? '' : str)
      .replaceAll('&', '&amp;')
      .replaceAll('<', '&lt;')
      .replaceAll('>', '&gt;')
      .replaceAll('"', '&quot;')
      .replaceAll("'", '&#039;');
  }

  function render(tabs) {
    tabBarEl.innerHTML = '';
    tabBarEl.appendChild(newTabBtn);

    tabs.forEach((tab) => {
      const div = document.createElement('div');
      div.className = 'tab' + (tab.active ? ' active' : '');

      const fav = document.createElement('img');
      fav.className = 'favicon';
      fav.src = tab.favicon || FALLBACK_ICON;
      fav.onerror = () => { fav.src = FALLBACK_ICON; };

      const title = document.createElement('span');
      title.className = 'title';
      title.textContent = tab.title || tab.url;

      const close = document.createElement('span');
      close.className = 'close';
      close.textContent = '×';
      close.title = '关闭标签';

      div.appendChild(fav);
      div.appendChild(title);
      div.appendChild(close);

      div.addEventListener('click', (e) => {
        if (e.target === close) {
          onClose && onClose(tab.id);
        } else {
          onSwitch && onSwitch(tab.id);
        }
      });

      tabBarEl.appendChild(div);
    });
  }

  global.TabsUI = { init, render, escapeHtml, FALLBACK_ICON };
})(window);
//（注：内容由AI生成）
