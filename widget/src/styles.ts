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
.gw-close[hidden],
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
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px 16px;
  overflow-y: auto;
  flex: 1 1 auto;
  overflow-wrap: anywhere;
}
.gw-body > * { flex: none; }
.gw-body :empty:not(button, input, textarea, img, br, hr, .gw-dot, .gw-sr),
.gw-body [hidden] { display: none; }
.gw-body [role=log]:empty { display: block; }
.gw-body button, .gw-body input, .gw-body textarea {
  font: inherit;
  color: inherit;
  background: ${s.backgroundColor};
  border: 1px solid ${surfaceBorder};
  border-radius: 10px;
  min-width: 0;
  max-width: 100%;
  min-height: 40px;
  padding: 6px 10px;
}
.gw-body button { cursor: pointer; overflow-wrap: anywhere; }
.gw-body button:hover { text-decoration: underline; }
.gw-body :focus-visible { outline: 2px solid currentColor; outline-offset: -3px; }
.gw-body .gw-send, .gw-body .gw-new, .gw-mine {
  color: ${accentInk};
  background: ${s.accentColor};
}
.gw-back { font-size: 32px; }
.gw-header:has(.gw-back:not([hidden])) { align-items: center; padding: 10px 12px; }
.gw-start { display: grid; gap: 10px; grid-template-columns: minmax(0, 1fr); }
.gw-start h3 { margin-top: 8px; font-size: 15px; }
.gw-start strong { margin-inline-start: auto; font-size: 13px; }
.gw-start .gw-item, .gw-start .gw-new {
  display: flex;
  gap: 8px;
  align-items: center;
  text-align: start;
  min-height: 46px;
}
.gw-dot {
  display: inline-block;
  margin-inline-start: auto;
  flex: none;
  width: 10px;
  height: 10px;
  border-radius: 50%;
  background: currentColor;
}
.gw-launcher { position: relative; }
.gw-launcher .gw-dot {
  position: absolute;
  top: 4px;
  right: 4px;
  width: 15px;
  height: 15px;
  border: 2px solid ${s.accentColor};
}
.gw-card, .gw-away {
  padding: 10px;
  border-radius: 10px;
  background: ${cardBg};
  font-size: 14px;
}
.gw-body .gw-log {
  flex: 1 1 260px;
  min-height: 100px;
  overflow: auto;
  overflow-anchor: none;
  overscroll-behavior: contain;
  padding: 4px;
}
.gw-row { padding: 4px 0; }
.gw-ticket { display: block; font-weight: 600; }
.gw-day, .gw-typing, .gw-state {
  color: ${surfaceMuted};
  font-size: 13px;
  padding: 6px 0;
  text-align: center;
}
.gw-bubble {
  width: fit-content;
  max-width: 90%;
  padding: 10px 12px;
  border-radius: 14px 14px 14px 3px;
  white-space: pre-wrap;
}
.gw-bubble:not(.gw-mine) { background: ${cardBg}; }
.gw-mine { margin-inline-start: auto; border-radius: 14px 14px 3px; }
.gw-bubble small, .gw-file, .gw-text > bdi { display: block; }
.gw-bubble a { color: inherit; }
.gw-bubble pre { white-space: pre-wrap; }
.gw-bubble ul, .gw-bubble ol { padding-inline-start: 20px; }
/* Keep the placeholder height while the picture decodes. */
.gw-file { min-height: 1lh; }
.gw-bubble img { display: block; width: 100%; max-height: 190px; object-fit: contain; }
.gw-bubble button { color: ${surfaceInk}; display: block; }
.gw-writer, .gw-address, .gw-options, .gw-files { display: flex; gap: 6px; align-items: end; }
.gw-address, .gw-options, .gw-files { flex-wrap: wrap; font-size: 14px; }
.gw-address label { flex: 1; min-width: 0; }
.gw-address input { display: block; width: 100%; }
.gw-writer textarea { flex: 1; resize: none; }
.gw-writer button { width: 42px; height: 44px; font-size: 18px; }
[dir=rtl] .gw-send { transform: scaleX(-1); }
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
  .gw-footer { flex-wrap: wrap; }
  .gw-footer > span { display: none; }
  .gw-launcher[aria-expanded=true] { visibility: hidden; }
  .gw-writer textarea, .gw-address input { font-size: 16px; }
  .gw-panel {
    position: fixed;
    z-index: 1;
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
