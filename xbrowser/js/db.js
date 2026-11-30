/* ============ IndexedDB 封装：书签 + 历史 ============ */
(function (global) {
  let db = null;

  function openDB() {
    return new Promise((resolve, reject) => {
      const req = indexedDB.open('TunnelBrowserDB', 1);
      req.onupgradeneeded = (e) => {
        const instance = e.target.result;
        if (!instance.objectStoreNames.contains('bookmarks')) {
          instance.createObjectStore('bookmarks', { keyPath: 'url' });
        }
        if (!instance.objectStoreNames.contains('history')) {
          instance.createObjectStore('history', { keyPath: 'url' });
        }
      };
      req.onsuccess = (e) => { db = e.target.result; resolve(db); };
      req.onerror = () => reject(req.error);
    });
  }

  function put(storeName, data) {
    return new Promise((resolve) => {
      const tx = db.transaction(storeName, 'readwrite');
      tx.objectStore(storeName).put(data);
      tx.oncomplete = () => resolve();
      tx.onerror = () => resolve();
    });
  }

  function getAll(storeName) {
    return new Promise((resolve) => {
      const arr = [];
      const req = db.transaction(storeName).objectStore(storeName).openCursor();
      req.onsuccess = (e) => {
        const cur = e.target.result;
        if (cur) { arr.push(cur.value); cur.continue(); }
        else resolve(arr);
      };
      req.onerror = () => resolve(arr);
    });
  }

  function del(storeName, key) {
    return new Promise((resolve) => {
      const tx = db.transaction(storeName, 'readwrite');
      tx.objectStore(storeName).delete(key);
      tx.oncomplete = () => resolve();
    });
  }

  function clear(storeName) {
    return new Promise((resolve) => {
      const tx = db.transaction(storeName, 'readwrite');
      tx.objectStore(storeName).clear();
      tx.oncomplete = () => resolve();
    });
  }

  global.BrowserDB = { openDB, put, getAll, del, clear };
})(window);
//（注：内容由AI生成）
