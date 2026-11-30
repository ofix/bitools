# Tunnel Browser 前端重构说明

## 目录结构
```
xbrowser-electron/
├─ main.js              # 主进程：窗口/标签/隧道进程/代理设置/IPC
├─ index.html           # 渲染层骨架（仅 DOM，无内联脚本）
├─ package.json         # 保持你现有配置不变（extraResources 携带 proxy.client.exe）
├─ css/
│  └─ style.css         # 全部样式（标签栏/地址栏/书签栏/下拉面板/弹窗/滚动条）
└─ js/
   ├─ db.js             # IndexedDB 封装（bookmarks / history 两个仓库）
   ├─ tabs.js           # 标签栏渲染，含 favicon 与兜底图标
   ├─ bookmarks.js      # 书签栏 + 书签编辑弹窗（标题/链接均可改）
   ├─ history.js        # 历史下拉面板（标题+链接，可滚动，单击新开标签）
   └─ app.js            # 入口：IPC 绑定、模块组装、当前页信息缓存
```

## 本次改动对照需求
1. **HTML 拆分**：内联 CSS/JS 全部移出，`index.html` 只保留 DOM 骨架；JS 按职责拆成 5 个 ES6 文件，按 `db → tabs → bookmarks → history → app` 顺序加载。
2. **书签弹窗**：点 ★ 弹出编辑框，预填当前页面标题与链接；标题可改、链接可改，保存后同时入库 `{ title, url, time }`；书签栏按标题展示；双击书签标题可再次编辑。
3. **标签 favicon**：主进程监听 `page-favicon-updated`，随 `tab-update` 下发；加载失败回退到内置地球图标。
4. **历史面板**：改为地址栏按钮下方的下拉面板，列表超长自动滚动；每条显示标题 + 实际链接，单击在新标签打开，× 删除单条，可一键清空。
5. **遮挡修复**：Electron 的 `BrowserView` 是原生层级，渲染层 z-index 盖不住。弹窗/下拉打开时，主进程通过 `overlay-state` IPC 把活动视图尺寸置 0，关闭后恢复，彻底解决历史弹窗被网页遮住的问题。
6. **未引入第三方 UI 库**：纯原生 CSS，离线打包友好；后续想换组件库直接替换 `css/style.css` 与 DOM 即可。

## 部署到 Windows 项目
把本目录下文件覆盖到 `E:\work\bitools\xbrowser\electron\`：
- `main.js`、`index.html`、`css/`、`js/` 直接覆盖；
- `package.json` 沿用你现有版本（`extraResources` 里 `proxy.client.exe` 配置不变）。

### Go 客户端配套要求
隧道客户端启动、SOCKS5 监听成功后，必须向 stdout 打印一行端口标记，主进程靠正则 `LISTEN_PORT=(\d+)` 解析：
```go
fmt.Printf("LISTEN_PORT=%d\n", port)
```
其它日志（组播发现、连接信息）照常打印到 stdout/stderr，不影响端口解析。

## 测试 / 打包
```powershell
# 开发调试（先把 proxy.client.exe 放到 electron 目录同级）
npm start

# 打包 NSIS 安装包，产物在 dist/
npm run dist
```

## 备注
- 当前仍使用 `BrowserView`（Electron 33 中已标记废弃但未移除）。若后续升级到移除该 API 的版本，再迁移到 `WebContentsView`，渲染层代码不用改。
- 书签与历史存在渲染进程 IndexedDB（`TunnelBrowserDB`），卸载/清缓存会丢失；如需持久化到磁盘，可后续改由主进程写 JSON 文件。
