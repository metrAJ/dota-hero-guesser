// Sound effects for game moments. Clips live in /static/sounds/.
// A mute toggle (.sound-toggle buttons) is remembered in localStorage.
//
// Each player's browser picks its own sounds; nothing is synced between
// players, so two people in the same duel usually hear different clips.
const GameSounds = (() => {
    const BASE = '/static/sounds/';
    const VOLUME = 0.5;
    const MUTE_KEY = 'soundMuted';
    const BAG_KEY = 'soundBag:';

    // Every wrong guess draws from this one pool (solo and duel alike).
    const WRONG = [
        'ow', 'wisp-deny', 'silenced', 'oy-oy-oy', 'ai-ai-ai', 'sad-trombone',
        'wan-bu-liao-la', 'ni-qi-bu-qi', 'next-level-play', 'shallow-graved',
        'wheres-your-stun', 'history-of-dota', 'eshche-razok', 'otkloneniia',
        'wait-for-it', 'to-hell', 'first-blood', 'ceb', 'lakad-matataag',
        'brutal-savage-rekt', 'easiest-money', 'ehto-gg', 'hell-and-back',
        'look-at-it-go', 'web-of-lies', 'illusion', 'you-fail', 'womp-womp',
        'dota-is-dying', 'waow', 'tiny-anger', 'chin-chopper', 'is-that-for-me',
    ];

    const EVENTS = {
        wrong: WRONG,
        // Solo win, by how many wrong guesses came first.
        win0: ['rampage'],
        win1: ['ultra-kill'],
        win2: ['triple-kill'],
        win3: ['double-kill'],
        win4: ['absolute-classic'],
        // Duel
        matchFound: ['match-found'],
        oppMiss: [
            'invoker-laugh', 'sniper-laugh', 'windranger-laugh', 'dark-willow-laugh',
            'slark-laugh', 'slardar-laugh', 'hehehe', 'two-ez', 'easiest-money',
            'brutal-savage-rekt', 'ehto-gg', 'look-at-it-go',
        ],
        duelWin: ['godlike', 'lakad-matataag', 'easiest-money', 'brutal-savage-rekt'],
        lose: ['to-hell', 'sad-trombone', 'womp-womp', 'ehto-gg'],
        draw: ['ceb'],
    };

    const cache = new Map();
    let current = null;
    let muted = localStorage.getItem(MUTE_KEY) === '1';

    function clip(name) {
        if (!cache.has(name)) {
            const audio = new Audio(`${BASE}${name}.mp3`);
            audio.preload = 'auto';
            cache.set(name, audio);
        }
        return cache.get(name);
    }

    function shuffle(list) {
        const a = list.slice();
        for (let i = a.length - 1; i > 0; i--) {
            const j = Math.floor(Math.random() * (i + 1));
            [a[i], a[j]] = [a[j], a[i]];
        }
        return a;
    }

    function readBag(event) {
        try {
            return JSON.parse(localStorage.getItem(BAG_KEY + event)) || { left: [], last: null };
        } catch (e) {
            return { left: [], last: null };
        }
    }

    // Shuffle bag: every clip in the pool plays once, in random order, before
    // any clip repeats. The bag is kept in localStorage, so the cycle carries
    // on across rounds and page reloads.
    function pick(event) {
        const pool = EVENTS[event];
        if (!pool || pool.length === 0) return null;
        if (pool.length === 1) return pool[0];

        const bag = readBag(event);
        let left = bag.left.filter(n => pool.includes(n)); // drop clips removed from the pool
        if (left.length === 0) {
            left = shuffle(pool);
            // Don't start the new cycle with the clip that ended the last one.
            if (left[0] === bag.last) left.push(left.shift());
        }
        const name = left.shift();
        localStorage.setItem(BAG_KEY + event, JSON.stringify({ left, last: name }));
        if (left.length > 0) clip(left[0]); // warm up the next one
        return name;
    }

    // play stops whatever is playing, so a game-over line cuts off a round sound.
    function play(event) {
        if (muted) return;
        const name = pick(event);
        if (!name) return;
        stop();
        current = clip(name);
        current.currentTime = 0;
        current.volume = VOLUME;
        // Browsers block audio until the page has had a click or key press.
        current.play().catch(() => {});
    }

    function stop() {
        if (current) {
            current.pause();
            current = null;
        }
    }

    function setMuted(value) {
        muted = value;
        localStorage.setItem(MUTE_KEY, muted ? '1' : '0');
        if (muted) stop();
        renderToggles();
    }

    function renderToggles() {
        document.querySelectorAll('.sound-toggle').forEach(btn => {
            btn.setAttribute('aria-pressed', String(!muted));
            btn.title = muted ? 'Sound off — click to turn on' : 'Sound on — click to mute';
            const icon = btn.querySelector('.material-icon');
            if (icon) icon.textContent = muted ? 'volume_off' : 'volume_up';
            btn.classList.toggle('muted', muted);
        });
    }

    // Only the next clip of each given event is loaded up front; the rest load
    // one step ahead as they come up, instead of fetching ~50 clips at once.
    function init(warmEvents = []) {
        document.querySelectorAll('.sound-toggle').forEach(btn => {
            btn.addEventListener('click', () => setMuted(!muted));
        });
        renderToggles();
        warmEvents.forEach(event => {
            const pool = EVENTS[event] || [];
            const next = pool.length === 1 ? pool[0] : readBag(event).left.find(n => pool.includes(n));
            if (next) clip(next);
        });
    }

    return { init, play, stop, setMuted, isMuted: () => muted, events: EVENTS };
})();
