(() => {
  // Header scroll border separation + article reading progress line
  const header = document.querySelector('.k-header');
  const progressBar = document.querySelector('[data-k-progress]');
  const articleEl = document.querySelector('[data-k-article]');
  const reducedMotion = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;

  let rafPending = false;
  const updateScroll = () => {
    rafPending = false;
    const y = window.scrollY || 0;
    if (header) header.setAttribute('data-scrolled', y > 8 ? 'true' : 'false');
    if (progressBar && articleEl && !reducedMotion) {
      const rect = articleEl.getBoundingClientRect();
      const total = Math.max(1, articleEl.offsetHeight - window.innerHeight * 0.65);
      const ratio = Math.min(1, Math.max(0, -rect.top / total));
      progressBar.style.transform = `scaleX(${ratio.toFixed(4)})`;
    }
  };
  const onScroll = () => {
    if (!rafPending) {
      rafPending = true;
      window.requestAnimationFrame(updateScroll);
    }
  };
  window.addEventListener('scroll', onScroll, { passive: true });
  updateScroll();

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

  // Cmd/Ctrl+K or '/' focuses instant search bar
  const searchInput = document.querySelector('[data-k-search]');
  if (searchInput) {
    document.addEventListener('keydown', (e) => {
      const tag = (e.target && e.target.tagName) || '';
      const inField = tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT';
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        searchInput.focus();
        searchInput.select();
      } else if (!inField && e.key === '/') {
        e.preventDefault();
        searchInput.focus();
      } else if (e.key === 'Escape' && document.activeElement === searchInput && searchInput.value) {
        searchInput.value = '';
        searchInput.dispatchEvent(new Event('input'));
      }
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

  // Docs & Blog instant filter + underline category tabs
  const tabBtns = Array.from(document.querySelectorAll('[data-k-filter-tab]'));
  const items = Array.from(document.querySelectorAll('[data-k-item]'));
  const groups = Array.from(document.querySelectorAll('[data-k-group]'));
  const emptyEl = document.querySelector('[data-k-empty]');

  if (items.length && (searchInput || tabBtns.length)) {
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
    for (const tab of tabBtns) {
      tab.addEventListener('click', () => {
        activeCategory = tab.getAttribute('data-k-filter-tab') || 'all';
        tabBtns.forEach((t) => {
          const on = t === tab;
          t.classList.toggle('is-active', on);
          t.setAttribute('aria-selected', String(on));
        });
        applyFilter();
      });
    }
  }

  // Sticky right-rail TOC active heading highlight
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
