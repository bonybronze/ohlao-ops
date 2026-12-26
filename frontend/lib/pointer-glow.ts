import { mountOpticalPointerGlow } from '@ai-design-system/effects'

const GLOW_SELECTOR =
  ".ops-navigation-link,.ops-navigation-sublink,.ops-workspace-header,.ops-sidebar-dock,.ops-login-card,.ops-login-feature,.ops-chart-detail,[data-slot='card']"

/**
 * 液态玻璃光学聚光阻尼跟随器：
 * 委托至 @ai-design-system/effects 的 mountOpticalPointerGlow（已上游收口）。
 */
export function initPointerGlow(): () => void {
  return mountOpticalPointerGlow({
    selector: GLOW_SELECTOR,
    xVar: '--ops-mx',
    yVar: '--ops-my',
    scrollAttr: 'opsScrolling',
  })
}
