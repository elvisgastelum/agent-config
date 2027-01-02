// The theme. This script runs before the first paint, so the page never shows the wrong theme first.
'use strict';

// saved keeps values in this browser. The browser may refuse: then nothing is remembered.
const saved = {
  get(key) {
    try {
      return localStorage.getItem(key);
    } catch {
      return null;
    }
  },
  set(key, value) {
    try {
      if (value === null) localStorage.removeItem(key);
      else localStorage.setItem(key, value);
    } catch {
      // not remembered
    }
  },
};

{
  const key = 'agi-guide:theme';
  const root = document.documentElement;
  const system = matchMedia('(prefers-color-scheme: dark)');
  const isDark = () => (root.dataset.theme ? root.dataset.theme === 'dark' : system.matches);

  const toggles = () => document.querySelectorAll('[data-theme-toggle]');
  const show = (pressed) => toggles().forEach((toggle) => toggle.setAttribute('aria-pressed', pressed));

  const apply = () => {
    const theme = saved.get(key);
    if (theme === 'dark' || theme === 'light') root.dataset.theme = theme;
    else delete root.dataset.theme;
    show(isDark());
  };

  root.classList.add('js');
  apply();
  system.addEventListener('change', apply);
  addEventListener('pageshow', apply); // also when Back shows a page as it was left
  addEventListener('DOMContentLoaded', () => {
    apply();
    toggles().forEach((toggle) => toggle.addEventListener('click', () => {
      const dark = !isDark();
      // The theme of the system needs no memory: the page follows the system again.
      saved.set(key, dark === system.matches ? null : dark ? 'dark' : 'light');
      root.dataset.theme = dark ? 'dark' : 'light'; // for a browser that remembers nothing
      show(dark);
    }));
  });
}
