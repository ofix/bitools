const fs = require('fs');
const path = require('path');

const files = [
  path.join(__dirname, 'bin', 'linux', 'httpd'),
  path.join(__dirname, 'bin', 'mac', 'httpd')
];

for (const f of files) {
  if (fs.existsSync(f)) {
    // 0o755: rwxr-xr-x
    fs.chmodSync(f, 0o755);
    console.log('[prebuild] 已赋予执行权限：', f);
  } else {
    console.log('[prebuild] 文件不存在，跳过：', f);
  }
}