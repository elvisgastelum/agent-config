// Motion on the home page: a bar for the scroll, art that plays once and moves with the scroll, steps that stay
// in the window, and parts that fade in. The page is complete without all of it.
if (document.body.classList.contains('home')) {
  const clamp = (n) => Math.min(Math.max(n, 0), 1);

  // follow runs update in the frame after the page has moved or changed its size, at most once a frame.
  const follow = (update, signal) => {
    let frame = 0;
    const schedule = () => {
      frame ||= requestAnimationFrame(() => {
        frame = 0;
        update();
      });
    };
    addEventListener('scroll', schedule, { passive: true, signal });
    addEventListener('resize', schedule, { signal });
    const observer = new ResizeObserver(schedule);
    observer.observe(document.body);
    signal?.addEventListener('abort', () => {
      cancelAnimationFrame(frame);
      observer.disconnect();
    });
  };

  // The bar follows also with less motion: it moves only as far as the person scrolls.
  const bar = el('div', { id: '_scrolled', hidden: true, ariaHidden: 'true' });
  document.body.append(bar);
  follow(() => {
    const most = document.documentElement.scrollHeight - innerHeight;
    bar.hidden = most < 1;
    if (most >= 1) bar.style.transform = `scaleX(${clamp(scrollY / most)})`;
  });

  // The art plays once: a CSS animation would start again after printing or when the motion setting changes.
  // A cancelled one also counts as played.
  const art = document.querySelector('.hero-art-svg');
  Promise.allSettled(art.getAnimations({ subtree: true }).map((a) => a.finished))
    .then(() => art.classList.add('played'));

  const hero = document.querySelector('.hero');
  const layers = [...hero.querySelectorAll('[data-depth]')];
  const how = document.querySelector('.how');
  const pane = how.querySelector('.how-inner');
  const steps = [...how.querySelectorAll('.steps li')];
  // Each part fades in at most once, also when the motion setting changes.
  const waiting = new Set(document.querySelectorAll('.install, .features, .how-inner, section.sections'));

  const effects = (signal) => {
    let last;
    // Not an IntersectionObserver for the fades: it reports after the part was painted, so the part would blink.
    // This runs in the frame of the scroll, before the paint.
    const update = () => {
      const y = scrollY;
      // After a jump, such as to an anchor, with the End key or on a reload, the content is simply there.
      const jump = last === undefined || Math.abs(y - last) > innerHeight / 2;
      last = y;
      // Not innerHeight: on a phone it changes while the address bar hides, which would move the layout.
      const room = document.documentElement.clientHeight;
      const height = pane.offsetHeight;
      const pinned = height <= room;
      how.classList.toggle('pinned', pinned); // before the track is measured

      const way = clamp(y / (hero.getBoundingClientRect().bottom + y));
      const top = Math.floor((room - height) / 2);
      let current = -1;
      if (pinned) {
        // The section, not the pane, which a fade moves.
        const style = getComputedStyle(how);
        const padding = parseFloat(style.paddingTop);
        const track = how.clientHeight - padding - parseFloat(style.paddingBottom);
        const start = how.getBoundingClientRect().top + how.clientTop + padding;
        const progress = clamp((top - start) / (track - height));
        current = Math.min(steps.length - 1, Math.floor(progress * steps.length));
      }
      // Reached when the content enters: nothing is painted in the padding above it, so it does not blink.
      const reached = [...waiting]
        .map((part) => [part, part.getBoundingClientRect()])
        .filter(([part, box]) => box.top + parseFloat(getComputedStyle(part).paddingTop) < innerHeight);

      for (const layer of layers) layer.style.transform = `translateY(${layer.dataset.depth * way}px)`;
      pane.style.top = pinned ? `${top}px` : '';
      steps.forEach((step, i) => step.classList.toggle('current', i === current));
      for (const [part, box] of reached) {
        waiting.delete(part);
        if (!jump && box.bottom > 0) part.classList.add('reveal');
      }
    };
    update();
    follow(update, signal);

    // Also when cancelled, as print does: with the class the part would fade in again.
    for (const type of ['animationend', 'animationcancel']) {
      document.addEventListener(type, (event) => {
        if (event.animationName === 'reveal') event.target.classList.remove('reveal');
      }, { signal });
    }
    // The page is again as without the script.
    signal.addEventListener('abort', () => {
      how.classList.remove('pinned');
      pane.style.top = '';
      steps.forEach((step) => step.classList.remove('current'));
      document.querySelectorAll('.reveal').forEach((part) => part.classList.remove('reveal'));
      layers.forEach((layer) => (layer.style.transform = ''));
    });
  };

  const calm = matchMedia('(prefers-reduced-motion: reduce)');
  let running;
  const apply = () => {
    running?.abort();
    if (calm.matches) return;
    running = new AbortController();
    effects(running.signal);
  };
  calm.addEventListener('change', apply);
  apply();
}
