// Header: the menu panel, and the keys of the search.
{
  const panel = document.querySelector('#_panel');
  const menu = document.querySelector('#_menu');
  const close = () => panel.matches(':popover-open') && panel.hidePopover();

  if (/Mac|iPhone|iPad/.test(navigator.platform)) {
    document.querySelectorAll('[data-search] kbd').forEach((kbd) => (kbd.textContent = '⌘K'));
  }
  // The focus never goes behind the panel. A click on the menu button closes the panel itself.
  document.addEventListener('focusin', ({ target }) => {
    if (panel.contains(target)) return;
    if (target === menu && !menu.matches(':focus-visible')) return;
    close();
  });
  // On a wide guide page the panel becomes the sidebar.
  matchMedia('(min-width: 60rem)').addEventListener('change', close);
  addEventListener('pagehide', close); // Back must not show it open
}
