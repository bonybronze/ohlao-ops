// CSS 层叠门禁：单源 token / 无新增 !important / 无 unlayered 规则 / 圆角单源
import { readFileSync } from 'node:fs';
const css = readFileSync(new URL('../frontend/app/globals.css', import.meta.url), 'utf8');
const fail = [];
if (!css.includes('@layer reset, theme, base, components, languages, effects, tokens, utilities, app;'))
  fail.push('层序声明缺失或被改');
const important = (css.match(/!important/g) || []).length;
if (important > 14) fail.push(`!important ${important} > 预算 14（仅 reduced-motion/主题切换/recharts 内联）`);
// unlayered 规则检测：顶层只许 @layer/@import/@theme/@custom-variant/注释
let depth = 0;
for (const [i, line] of css.split('\n').entries()) {
  const t = line.trim();
  if (depth === 0 && t && !t.startsWith('/*') && !t.startsWith('*') && !t.startsWith('@') && t !== '}')
    fail.push(`第 ${i + 1} 行 unlayered 规则: ${t.slice(0, 60)}`);
  depth += (line.match(/\{/g) || []).length - (line.match(/\}/g) || []).length;
}
if (!css.includes('--ops-radius-control:min(')) fail.push('圆角单源封顶被移除');
if (fail.length) { console.error(fail.join('\n')); process.exit(1); }
console.log(`css layers ok (!important=${important}/14)`);
