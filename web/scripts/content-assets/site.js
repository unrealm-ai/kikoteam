(() => {
  // Mobile docs sidebar drawer
  const openBtn = document.querySelector('[data-k-drawer-open]');
  const closeBtns = document.querySelectorAll('[data-k-drawer-close]');
  if (openBtn) {
    const setOpen = (open) => {
      document.body.classList.toggle('k-drawer-open', open);
      openBtn.setAttribute('aria-expanded', String(open));
    };
    openBtn.addEventListener('click', () => setOpen(!document.body.classList.contains('k-drawer-open')));
    closeBtns.forEach((btn) => btn.addEventListener('click', () => setOpen(false)));
    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape' && document.body.classList.contains('k-drawer-open')) setOpen(false);
    });
  }

  // Code copy buttons
  document.querySelectorAll('[data-k-copy]').forEach((btn) => {
    btn.addEventListener('click', async () => {
      const block = btn.closest('.k-code-block');
      const code = block ? block.querySelector('pre code') : null;
      if (!code || !navigator.clipboard) return;
      const original = btn.textContent;
      const copied = btn.getAttribute('data-k-copied') || 'Copied';
      try {
        await navigator.clipboard.writeText(code.textContent || '');
        btn.textContent = copied;
        window.setTimeout(() => {
          btn.textContent = original;
        }, 1600);
      } catch {
        // Ignore clipboard denial in restricted contexts.
      }
    });
  });

  // Docs & Blog client-side instant filter
  const searchInput = document.querySelector('[data-k-search]');
  const chipBtns = Array.from(document.querySelectorAll('[data-k-filter-chip]'));
  const items = Array.from(document.querySelectorAll('[data-k-item]'));
  const groups = Array.from(document.querySelectorAll('[data-k-group]'));
  const emptyEl = document.querySelector('[data-k-empty]');

  if (items.length && (searchInput || chipBtns.length)) {
    let activeCategory = 'all';
    const applyFilter = () => {
      const q = (searchInput ? searchInput.value : '').trim().toLowerCase();
      let visible = 0;
      for (const el of items) {
        const hay = (el.getAttribute('data-k-haystack') || '').toLowerCase();
        const cat = el.getAttribute('data-k-category') || '';
        const matchCat = activeCategory === 'all' || cat === activeCategory;
        const matchQ = !q || hay.includes(q);
        const show = matchCat && matchQ;
        el.hidden = !show;
        if (show) visible += 1;
      }
      for (const grp of groups) {
        const hasVisible = Boolean(grp.querySelector('[data-k-item]:not([hidden])'));
        grp.hidden = !hasVisible;
      }
      if (emptyEl) emptyEl.hidden = visible > 0;
    };

    if (searchInput) searchInput.addEventListener('input', applyFilter);
    for (const chip of chipBtns) {
      chip.addEventListener('click', () => {
        activeCategory = chip.getAttribute('data-k-filter-chip') || 'all';
        chipBtns.forEach((c) => {
          const on = c === chip;
          c.classList.toggle('is-active', on);
          c.setAttribute('aria-pressed', String(on));
        });
        applyFilter();
      });
    }
  }

  // Right-rail TOC active heading highlight
  const tocLinks = Array.from(document.querySelectorAll('.k-toc a[href^="#"]'));
  if (tocLinks.length && 'IntersectionObserver' in window) {
    const map = new Map();
    const headings = [];
    for (const link of tocLinks) {
      const id = decodeURIComponent(link.getAttribute('href').slice(1));
      const h = document.getElementById(id);
      if (h) {
        map.set(h, link);
        headings.push(h);
      }
    }
    const setActive = (link) => {
      tocLinks.forEach((l) => l.classList.toggle('is-active', l === link));
    };
    const observer = new IntersectionObserver(
      (entries) => {
        const visible = entries
          .filter((e) => e.isIntersecting)
          .sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top);
        if (visible.length) setActive(map.get(visible[0].target));
      },
      { rootMargin: '-76px 0px -68% 0px', threshold: [0, 1] }
    );
    headings.forEach((h) => observer.observe(h));
    if (tocLinks[0]) setActive(tocLinks[0]);
  }
})();
