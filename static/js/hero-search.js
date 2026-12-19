// Type-to-search for the hero pool. There is no search box: typing anywhere on
// the page highlights matching heroes. Backspace edits, Escape clears, and
// Enter picks the first hero that matches and can still be picked.
// Hero cards are `.hero-card` buttons carrying `data-name` (lower case).
const HeroSearch = (() => {
    let query = '';
    let pool = null;
    let indicator = null;
    let isEnabled = () => true;

    function init(options = {}) {
        pool = document.querySelector(options.pool || '#heroes');
        if (options.enabled) isEnabled = options.enabled;

        indicator = document.createElement('div');
        indicator.className = 'search-indicator';
        indicator.setAttribute('aria-live', 'polite');
        document.body.appendChild(indicator);

        document.addEventListener('keydown', onKeyDown);
    }

    function onKeyDown(event) {
        if (event.ctrlKey || event.metaKey || event.altKey || event.isComposing) return;
        const target = event.target;
        // Text fields keep their keys. A range slider (the volume) doesn't use
        // letters, so typing a hero name still works right after touching it.
        const isSlider = target && target.tagName === 'INPUT' && target.type === 'range';
        if (target && !isSlider && (target.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName))) return;
        if (!isEnabled()) return;

        const key = event.key;
        if (key === 'Escape') {
            if (query) { event.preventDefault(); clear(); }
            return;
        }
        if (key === 'Backspace') {
            if (!query) return;
            event.preventDefault();
            set(query.slice(0, -1));
            return;
        }
        if (key === 'Enter') {
            if (!query) return;
            event.preventDefault();
            const first = firstMatch();
            clear();
            if (first) first.click();
            return;
        }
        if (key.length !== 1) return;
        if (key === ' ' && !query) return; // keep Space for buttons and scrolling
        if (!/[\p{L}\p{N} '\-]/u.test(key)) return;
        event.preventDefault();
        set(query + key);
    }

    function set(value) {
        query = value;
        apply();
        const first = firstMatch();
        if (first) first.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
    }

    function clear() {
        set('');
    }

    function firstMatch() {
        return pool ? pool.querySelector('.hero-card.match:not(:disabled)') : null;
    }

    // apply re-marks matches; call it again after the pool is re-rendered.
    function apply() {
        const q = query.trim().toLowerCase();
        if (pool) {
            pool.classList.toggle('searching', q.length > 0);
            pool.querySelectorAll('.hero-card').forEach(card => {
                card.classList.toggle('match', q.length > 0 && (card.dataset.name || '').includes(q));
            });
        }
        if (indicator) {
            const matches = pool && q ? pool.querySelectorAll('.hero-card.match:not(:disabled)').length : 0;
            indicator.textContent = '';
            if (query) {
                const text = document.createElement('span');
                text.className = 'search-query';
                text.textContent = query;
                const hint = document.createElement('span');
                hint.className = 'search-hint';
                hint.textContent = matches ? `${matches} match${matches === 1 ? '' : 'es'} · Enter to pick · Esc to clear` : 'No matches · Esc to clear';
                indicator.append(text, hint);
            }
            indicator.classList.toggle('visible', query.length > 0);
            indicator.classList.toggle('empty', query.length > 0 && matches === 0);
        }
    }

    return { init, apply, clear };
})();
