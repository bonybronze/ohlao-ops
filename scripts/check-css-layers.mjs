// CSS 层叠门禁：入口清单限制 / 递归解析按层拆分模块 / 无新增 !important / 无 unlayered 规则 / 圆角单源
import { existsSync, readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const ENTRY_PATH = path.resolve(__dirname, '../frontend/app/globals.css');
const MAX_ENTRY_LINES = 45;
const MAX_IMPORTANT = 14;
const REQUIRED_LAYER_ORDER = '@layer reset, theme, base, components, languages, effects, tokens, utilities, app;';
const LOCAL_IMPORT_RE = /^\s*@import\s+(?:url\(\s*)?['"](\.\.?\/[^'"]+\.css)['"]\s*\)?\s*;\s*$/;
const ALLOWED_TOP_LEVEL_AT_RE = /^@(?:layer|import|theme|custom-variant|keyframes|property)\b/;

function stripBlockCommentsPreserveLines(css) {
  let out = '';
  let inComment = false;
  for (let i = 0; i < css.length; i += 1) {
    if (!inComment && css[i] === '/' && css[i + 1] === '*') {
      inComment = true;
      out += '  ';
      i += 1;
    } else if (inComment && css[i] === '*' && css[i + 1] === '/') {
      inComment = false;
      out += '  ';
      i += 1;
    } else if (inComment) {
      out += css[i] === '\n' ? '\n' : ' ';
    } else {
      out += css[i];
    }
  }
  return out;
}

function collectCssGraph(entryPath) {
  const visited = new Set();
  const files = [];

  function visit(filePath) {
    const abs = path.resolve(filePath);
    if (visited.has(abs)) return;
    visited.add(abs);
    if (!existsSync(abs)) {
      files.push({ abs, rel: path.relative(path.resolve(__dirname, '..'), abs).replace(/\\/g, '/'), missing: true, content: '' });
      return;
    }
    const content = readFileSync(abs, 'utf8');
    const rel = path.relative(path.resolve(__dirname, '..'), abs).replace(/\\/g, '/');
    files.push({ abs, rel, missing: false, content });

    const dir = path.dirname(abs);
    for (const line of stripBlockCommentsPreserveLines(content).split(/\r?\n/)) {
      const m = line.match(LOCAL_IMPORT_RE);
      if (m) visit(path.resolve(dir, m[1]));
    }
  }

  visit(entryPath);
  return files;
}

const files = collectCssGraph(ENTRY_PATH);
const entry = files[0];
const fail = [];

if (!entry || entry.missing) {
  fail.push('入口文件 frontend/app/globals.css 缺失');
} else {
  const entryLines = entry.content.replace(/\r?\n$/, '').split(/\r?\n/).length;
  if (entryLines > MAX_ENTRY_LINES) {
    fail.push(`globals.css 入口应保持轻量清单（当前 ${entryLines} 行 > 上限 ${MAX_ENTRY_LINES} 行），业务样式请放入 frontend/styles/`);
  }
  if (!entry.content.includes(REQUIRED_LAYER_ORDER)) {
    fail.push('层序声明缺失或被改');
  }
  if (files.length <= 1) {
    fail.push('globals.css 未引入任何 frontend/styles/*.css 模块');
  }
}

let totalImportant = 0;
let combinedCss = '';

for (const file of files) {
  if (file.missing) {
    fail.push(`引用的样式模块不存在: ${file.rel}`);
    continue;
  }
  combinedCss += `\n${file.content}`;
  const clean = stripBlockCommentsPreserveLines(file.content);
  totalImportant += (clean.match(/!important/g) || []).length;

  // unlayered 规则检测：每个模块的顶层（depth=0）只允许 @layer/@import/@theme/@custom-variant/@keyframes/@property/空行/闭合括号
  let depth = 0;
  for (const [i, line] of clean.split(/\r?\n/).entries()) {
    const t = line.trim();
    if (depth === 0 && t && t !== '}' && !ALLOWED_TOP_LEVEL_AT_RE.test(t)) {
      fail.push(`${file.rel} 第 ${i + 1} 行 unlayered 规则: ${t.slice(0, 60)}`);
    }
    depth += (line.match(/\{/g) || []).length - (line.match(/\}/g) || []).length;
    if (depth < 0) {
      fail.push(`${file.rel} 第 ${i + 1} 行花括号不匹配（多余 }）`);
      depth = 0;
    }
  }
  if (depth !== 0) {
    fail.push(`${file.rel} 花括号未闭合（末尾 depth=${depth}）`);
  }
}

if (totalImportant > MAX_IMPORTANT) {
  fail.push(`!important ${totalImportant} > 预算 ${MAX_IMPORTANT}（仅 reduced-motion/主题切换/recharts 内联）`);
}
if (!combinedCss.includes('--ops-radius-control:min(')) {
  fail.push('圆角单源封顶被移除');
}

if (fail.length) {
  console.error(fail.join('\n'));
  process.exit(1);
}

const entryLineCount = entry.content.replace(/\r?\n$/, '').split(/\r?\n/).length;
console.log(
  `css layers ok (entry=${entryLineCount}/${MAX_ENTRY_LINES} lines, modules=${files.length - 1}, !important=${totalImportant}/${MAX_IMPORTANT})`,
);
