// The ways to install, as tabs. The roles are set here, so that without JavaScript nothing claims to be a tab.
const install = document.querySelector('.install');
if (install) {
  const ways = [...install.querySelectorAll('.install-way')];
  const list = el('div', { className: 'install-tabs' });
  list.setAttribute('role', 'tablist');
  list.setAttribute('aria-labelledby', '_install');
  const tabs = ways.map((way, i) => {
    const tab = el('button', { type: 'button', id: `_install-tab-${i + 1}` }, way.querySelector('h3').textContent);
    tab.setAttribute('role', 'tab');
    tab.setAttribute('aria-controls', `_install-way-${i + 1}`);
    way.id = `_install-way-${i + 1}`;
    way.setAttribute('role', 'tabpanel');
    way.setAttribute('aria-labelledby', tab.id);
    return tab;
  });
  list.append(...tabs);

  const select = (n) => {
    tabs.forEach((tab, i) => {
      tab.setAttribute('aria-selected', String(i === n));
      tab.tabIndex = i === n ? 0 : -1;
      ways[i].hidden = i !== n;
    });
  };

  tabs.forEach((tab, i) => {
    tab.addEventListener('click', () => select(i));
    tab.addEventListener('keydown', (event) => {
      // With a modifier the key is the browser's, such as Alt+Left for back.
      if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
      const to = { ArrowLeft: i - 1, ArrowRight: i + 1, Home: 0, End: tabs.length - 1 }[event.key];
      if (to === undefined) return;
      event.preventDefault();
      const n = (to + tabs.length) % tabs.length;
      select(n);
      tabs[n].focus();
    });
  });
  install.querySelector('h2').after(list);
  select(0);
}
