// Shadow DOM stylesheet with full host-CSS reset (:host { all: initial }).

import { borderInk, cardSurface, contrastInk, mutedInk, type ResolvedWidgetSettings } from './settings'

export function buildStyles(s: ResolvedWidgetSettings): string {
  const accentInk = contrastInk(s.accentColor)
  const surfaceInk = contrastInk(s.backgroundColor)
  const surfaceMuted = mutedInk(s.backgroundColor)
  const surfaceBorder = borderInk(s.backgroundColor)
  const cardBg = cardSurface(s.backgroundColor)
  const sideProp = s.position === 'left' ? 'left' : 'right'

  return `
:host {
  all: initial;
  position: fixed;
  ${sideProp}: ${s.horizontalPadding}px;
  bottom: ${s.verticalPadding}px;
  z-index: 2147483000;
  font-family: system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
  font-size: 15px;
  line-height: 1.5;
  color: ${surfaceInk};
  -webkit-font-smoothing: antialiased;
}
*, *::before, *::after {
  box-sizing: border-box;
  margin: 0;
  padding: 0;
}
.gw-root {
  display: flex;
  flex-direction: column;
  align-items: ${s.position === 'left' ? 'flex-start' : 'flex-end'};
  gap: 12px;
  color: ${surfaceInk};
}
.gw-launcher {
  all: unset;
  box-sizing: border-box;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 56px;
  height: 56px;
  min-width: 48px;
  min-height: 48px;
  border-radius: 9999px;
  background: ${s.accentColor};
  color: ${accentInk};
  box-shadow: 0 8px 24px rgba(0, 0, 0, 0.22);
  cursor: pointer;
  transition: transform 140ms ease, box-shadow 140ms ease;
}
.gw-launcher:hover {
  transform: translateY(-1px);
  box-shadow: 0 10px 28px rgba(0, 0, 0, 0.28);
}
.gw-launcher:focus-visible,
.gw-close:focus-visible,
.gw-lang:focus-visible {
  outline: 3px solid ${s.accentColor};
  outline-offset: 2px;
}
.gw-launcher[hidden],
.gw-panel[hidden] {
  display: none !important;
}
.gw-panel {
  width: min(380px, calc(100vw - 32px));
  max-height: min(560px, calc(100dvh - 104px));
  display: flex;
  flex-direction: column;
  overflow: hidden;
  border-radius: 16px;
  border: 1px solid ${surfaceBorder};
  background: ${s.backgroundColor};
  color: ${surfaceInk};
  box-shadow: 0 16px 48px rgba(0, 0, 0, 0.24);
}
.gw-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  padding: 18px 18px 16px;
  background: ${s.accentColor};
  color: ${accentInk};
}
.gw-title {
  font-size: 18px;
  font-weight: 700;
  line-height: 1.3;
  word-break: break-word;
}
.gw-greeting {
  margin-top: 4px;
  font-size: 14px;
  line-height: 1.45;
  opacity: 0.94;
  word-break: break-word;
}
.gw-close {
  all: unset;
  box-sizing: border-box;
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 44px;
  height: 44px;
  min-width: 44px;
  min-height: 44px;
  border-radius: 10px;
  color: ${accentInk};
  cursor: pointer;
}
.gw-close:hover {
  background: rgba(127, 127, 127, 0.22);
}
.gw-close:focus-visible {
  outline: 2px solid ${accentInk};
  outline-offset: 2px;
}
.gw-body {
  padding: 18px;
  display: flex;
  flex-direction: column;
  gap: 14px;
  overflow-y: auto;
  flex: 1 1 auto;
}
.gw-card {
  padding: 14px;
  border-radius: 12px;
  border: 1px solid ${surfaceBorder};
  background: ${cardBg};
}
.gw-card-title {
  font-size: 15px;
  font-weight: 600;
  margin-bottom: 4px;
}
.gw-card-text {
  font-size: 14px;
  color: ${surfaceMuted};
}
.gw-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 12px 18px;
  border-top: 1px solid ${surfaceBorder};
  font-size: 13px;
  color: ${surfaceMuted};
}
.gw-lang-wrap {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.gw-lang {
  font: inherit;
  font-size: 14px;
  min-height: 36px;
  padding: 4px 8px;
  border-radius: 8px;
  border: 1px solid ${surfaceBorder};
  background: ${s.backgroundColor};
  color: ${surfaceInk};
  cursor: pointer;
}
.gw-sr {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip-path: inset(50%);
  white-space: nowrap;
}
@media (max-width: 640px) {
  :host {
    left: 16px;
    right: 16px;
    bottom: max(16px, env(safe-area-inset-bottom));
  }
  .gw-panel {
    position: fixed;
    inset: 0;
    width: 100%;
    height: 100dvh;
    max-height: none;
    border-radius: 0;
    border: 0;
    padding-bottom: env(safe-area-inset-bottom);
  }
}
@media (prefers-reduced-motion: reduce) {
  .gw-launcher {
    transition: none;
  }
}
`.trim()
}
