# Liquid Glass pilot (vendored)

Source: https://github.com/bilalgursen/liquid-glass (commit `38ed8b9`)
License: MIT — see `LICENSE` in this directory (Copyright (c) 2026 Bilal Abdullah Gürşen).
Copied 2026-12-24 with the project owner's approval, as a pilot.

Only the dependency closure of three controls is vendored:
`GlassButton` (`glass-button.tsx`), `GlassTabs` (`glass-tabs.tsx`),
`GlassTabBar` (`glass-tab-bar.tsx`), plus their engine files
(`engine.ts`, `dom-snapshot.ts`, `glass-layer.tsx`, `glass-lens.tsx`,
`glass-surface.tsx`, `glass-adapt.ts`, `glass-tab-bar-motion.ts`).

Behaviour dependencies are pinned exactly (beta API may change):
`@ui-sdk/core@0.1.0-beta.13`, `@ui-sdk/react@0.1.0-beta.13`.

Policy: CSS glass is the default everywhere. Liquid glass is opt-in via
外观与主题 → 液态玻璃（试点）, stored in localStorage
(`ohlao-ops:liquid-glass`), and lazy-loaded so the engine chunk is not
fetched until enabled. Without WebGL2 or with reduced motion the vendored
components degrade to their CSS fallback.
