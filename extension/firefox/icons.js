// Small line icons for the popup, drawn for GoVault on a 24-unit grid.
// Each entry is SVG content; icon() wraps it with a colour.
"use strict";

const ICONS = {
  login: '<rect x="5" y="3" width="14" height="18" rx="3"/><circle cx="12" cy="10" r="2.5"/><path d="M12 12.5V17"/>',
  note: '<path d="M6 3h9l4 4v14H6z"/><path d="M15 3v4h4M9 11h7M9 14h7M9 17h5"/>',
  card: '<rect x="3" y="6" width="18" height="12" rx="2"/><path d="M3 10h18M7 15h4"/>',
  identity: '<rect x="3" y="5" width="18" height="14" rx="2"/><circle cx="9" cy="11" r="2.2"/><path d="M5.5 16.5c.8-1.8 2-2.5 3.5-2.5s2.7.7 3.5 2.5M14 10h4M14 13h4"/>',
  sshKey: '<rect x="3" y="4" width="18" height="16" rx="2"/><path d="m7 9 3 3-3 3M12 15h5"/>',
  bank: '<path d="M3 9 12 4l9 5M5 9v8M9.5 9v8M14.5 9v8M19 9v8M3 20h18"/>',
  license: '<rect x="3" y="5" width="18" height="14" rx="2"/><path d="M7 10h6M7 13h10M7 16h4"/><circle cx="17" cy="9.5" r="1.5"/>',
  passport: '<rect x="5" y="3" width="14" height="18" rx="2"/><circle cx="12" cy="10" r="3.2"/><path d="M8.8 10h6.4M12 6.8c1 1 1.4 2 1.4 3.2s-.4 2.2-1.4 3.2c-1-1-1.4-2-1.4-3.2s.4-2.2 1.4-3.2M9 17h6"/>',
  star: '<path d="m12 3 2.7 5.6 6.1.8-4.5 4.2 1.1 6.1L12 16.8l-5.4 2.9 1.1-6.1-4.5-4.2 6.1-.8z"/>',
  generator: '<circle cx="8" cy="15" r="4"/><path d="m11 12 8-8M16 7l2 2M14 9l2 2"/>',
  folder: '<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>',
  gear: '<path d="M19.03 10.43 L21.52 10.76 L21.52 13.24 L19.03 13.57 L18.08 15.86 L19.61 17.85 L17.85 19.61 L15.86 18.08 L13.57 19.03 L13.24 21.52 L10.76 21.52 L10.43 19.03 L8.14 18.08 L6.15 19.61 L4.39 17.85 L5.92 15.86 L4.97 13.57 L2.48 13.24 L2.48 10.76 L4.97 10.43 L5.92 8.14 L4.39 6.15 L6.15 4.39 L8.14 5.92 L10.43 4.97 L10.76 2.48 L13.24 2.48 L13.57 4.97 L15.86 5.92 L17.85 4.39 L19.61 6.15 L18.08 8.14 Z"/><circle cx="12" cy="12" r="3"/>',
  chevron: '<path d="m9 6 6 6-6 6"/>',
  back: '<path d="m15 6-6 6 6 6"/>',
  copy: '<rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2"/>',
  sync: '<path d="M20 12a8 8 0 0 1-14.3 4.9M4 12a8 8 0 0 1 14.3-4.9"/><path d="M18.5 3v4.2h-4.2M5.5 21v-4.2h4.2"/>',
  lock: '<rect x="5" y="11" width="14" height="10" rx="2"/><path d="M8 11V8a4 4 0 0 1 8 0v3"/>',
  fingerprint: '<path d="M7 11a5 5 0 0 1 10 0c0 3-.5 5.5-1.5 8M9.5 20c.8-2.4 1.2-5.4 1.2-8.2 0-.8.6-1.3 1.3-1.3s1.3.6 1.3 1.3M4.5 15c.3-1.2.5-2.6.5-4a7 7 0 0 1 14 0"/>',
  clock: '<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>',
};

// Colours per category, chosen to be told apart in light and dark mode.
const TYPE_STYLE = {
  1: { icon: "login", color: "#5b6b7f" },
  2: { icon: "note", color: "#c28a00" },
  3: { icon: "card", color: "#2f7d32" },
  4: { icon: "identity", color: "#7b4bc4" },
  5: { icon: "sshKey", color: "#37474f" },
  6: { icon: "bank", color: "#b26a00" },
  7: { icon: "license", color: "#00838f" },
  8: { icon: "passport", color: "#1d5fbf" },
};

function icon(name, color = "currentColor", size = 18) {
  const span = document.createElement("span");
  span.className = "ico";
  // The markup is the extension's own (ICONS); DOMParser keeps it out of
  // innerHTML, which add-on review flags.
  const markup = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${ICONS[name] || ""}</svg>`;
  const svg = document.importNode(new DOMParser().parseFromString(markup, "image/svg+xml").documentElement, true);
  svg.setAttribute("width", String(size));
  svg.setAttribute("height", String(size));
  svg.setAttribute("stroke", color);
  span.append(svg);
  return span;
}
