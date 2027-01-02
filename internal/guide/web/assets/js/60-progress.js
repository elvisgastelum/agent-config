// Reading: a bar shows how far the page is, and the list of the headings marks the current one.
if (!document.body.classList.contains('home')) {
  const near = 2; // how far in px two places of the page may be to count as one
  const bar = el('div', { id: '_progress', hidden: true, ariaHidden: 'true' });
  document.body.append(bar);

  // The list is in the page twice, so each heading has two links.
  const contents = document.querySelector('#_contents');
  const links = [...document.querySelectorAll('#_contents a[href^="#"]')];
  const places = [...new Set(links.map((link) => link.hash))]
    .map((hash) => ({
      hash,
      heading: document.getElementById(decodeURIComponent(hash.slice(1))),
      links: links.filter((link) => link.hash === hash),
    }))
    .filter((place) => place.heading);
  const placeOf = (hash) => places.find((place) => place.hash === hash);

  // position is the scrollY at which a jump puts the heading.
  const position = ({ heading }) =>
    heading.getBoundingClientRect().top + scrollY - parseFloat(getComputedStyle(heading).scrollMarginTop);

  // The last headings cannot reach the top of the window, so they share the rest of the way.
  const placeAt = (y, most) => {
    if (most < 1) return undefined;
    const starts = places.map(position);
    const last = starts.findLastIndex((start) => start <= most);
    const from = Math.max(0, starts[last] ?? 0);
    const rest = starts.length - 1 - last;
    for (let j = 1; j <= rest; j++) starts[last + j] = from + ((most - from) * j) / rest;
    return places[starts.findLastIndex((start) => start <= y + near)];
  };

  let current;
  const mark = (place) => {
    if (place === current) return;
    current?.links.forEach((link) => link.removeAttribute('aria-current'));
    current = place;
    current?.links.forEach((link) => link.setAttribute('aria-current', 'location'));
    const link = current?.links.find((a) => a.checkVisibility());
    if (!link || contents.scrollHeight <= contents.clientHeight) return;
    // Not scrollIntoView, which could also move the window.
    const box = contents.getBoundingClientRect();
    const { top, bottom } = link.getBoundingClientRect();
    if (top < box.top) contents.scrollTop -= box.top - top;
    else if (bottom > box.bottom) contents.scrollTop += bottom - box.bottom;
  };

  // The place a link or the address led to. It stays current as long as the page is where the jump put it.
  let jump = placeOf(location.hash);
  let scrolled = false;
  let waiting = false;
  const update = () => {
    const most = document.documentElement.scrollHeight - innerHeight;
    const y = scrollY;
    bar.hidden = most < 1;
    if (most >= 1) bar.style.transform = `scaleX(${Math.min(Math.max(y / most, 0), 1)})`;

    const there = jump && Math.abs(y - Math.min(Math.max(position(jump), 0), Math.max(most, 0))) <= near;
    // Only a scroll drops the jump: a click comes before its scroll.
    if (scrolled && !there) jump = undefined;
    scrolled = waiting = false;
    mark(there ? jump : placeAt(y, most));
  };
  const schedule = () => {
    if (waiting) return;
    waiting = true;
    requestAnimationFrame(update);
  };

  addEventListener('scroll', () => {
    scrolled = true;
    schedule();
  }, { passive: true });
  addEventListener('resize', schedule);
  addEventListener('hashchange', () => {
    jump = placeOf(location.hash);
    schedule();
  });
  // A second click on the same link has no hashchange.
  document.addEventListener('click', (event) => {
    const link = event.target.closest('a[href^="#"]');
    if (!link || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return; // those open a tab or window
    jump = placeOf(link.hash);
    schedule();
  });
  // An opened answer or details moves the headings. The observer also makes the first update.
  new ResizeObserver(schedule).observe(document.body);
}
