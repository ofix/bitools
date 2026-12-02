// main.js
const fs = require('fs')
const path = require('path')
const { ipcMain } = require('electron')

const TPL_ROOT = path.join(__dirname, 'proxy-templates')

// 读取ini简易解析（只支持key=value）
function readCommonIni() {
  const txt = fs.readFileSync(path.join(TPL_ROOT, 'common.ini'), 'utf8')
  const vars = {}
  txt.split(/\r?\n/).forEach(line=>{
    line = line.trim()
    if(!line || line.startsWith('#')) return
    const [k,v] = line.split('=',2)
    vars[k.trim()] = v.trim()
  })
  return vars
}

// 加载模板 + 替换占位符
function renderTemplate(tplPath, extra={}) {
  let txt = fs.readFileSync(tplPath, 'utf8')
  const base = readCommonIni()
  const ctx = {...base, ...extra}
  for(const [k,v] of Object.entries(ctx)){
    const reg = new RegExp(`\\$\\{${k}\\}`, 'g')
    txt = txt.replace(reg, v)
  }
  return txt
}

// 接口：获取渲染后的shell代理脚本
ipcMain.handle('render-proxy-template', async (_, tplName, vars)=>{
  const fp = path.join(TPL_ROOT, 'shell', tplName)
  return renderTemplate(fp, vars)
})

// 接口：获取镜像源脚本
ipcMain.handle('render-mirror-template', async (_, tplName, vars)=>{
  const fp = path.join(TPL_ROOT, 'mirror', tplName)
  return renderTemplate(fp, vars)
})

// 接口：列出所有可用模板
ipcMain.handle('list-template-files', async (_, type)=>{
  const dir = path.join(TPL_ROOT, type)
  return fs.readdirSync(dir).filter(n=>n.endsWith('.proxy'))
})

