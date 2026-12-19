// Sound effects for game moments. Clips live in /static/sounds/.
// The mute button (.sound-toggle) and volume slider (.sound-volume) are
// remembered in localStorage.
//
// Solo picks its own clips here. In a duel the server picks each clip and
// sends its name to both players (playClip), so they hear the same sound.
const GameSounds = (() => {
    const BASE = '/static/sounds/';
    const DEFAULT_VOLUME = 0.5;
    const MUTE_KEY = 'soundMuted';
    const VOLUME_KEY = 'soundVolume';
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
        // Duel: round and end-of-duel clips come from the server.
        matchFound: ['match-found'],
    };

    const cache = new Map();
    let current = null;
    let muted = localStorage.getItem(MUTE_KEY) === '1';
    let volume = readVolume();

    function readVolume() {
        const v = parseFloat(localStorage.getItem(VOLUME_KEY));
        return Number.isFinite(v) && v >= 0 && v <= 1 ? v : DEFAULT_VOLUME;
    }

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
        if (muted || volume === 0) return;
        const name = pick(event);
        if (name) start(name);
    }

    // Plays a clip by file name, as chosen by the server for a duel.
    function playClip(name) {
        if (muted || volume === 0) return;
        if (typeof name !== 'string' || !/^[a-z0-9-]+$/.test(name)) return;
        start(name);
    }

    function start(name) {
        stop();
        current = clip(name);
        current.currentTime = 0;
        current.volume = volume;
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
        // Unmuting at volume 0 would stay silent, so bring the volume back up.
        if (!muted && volume === 0) setVolume(DEFAULT_VOLUME);
        renderControls();
    }

    // value is 0..1. Moving the slider while muted turns sound back on.
    function setVolume(value) {
        volume = Math.min(Math.max(value, 0), 1);
        localStorage.setItem(VOLUME_KEY, String(volume));
        if (current) current.volume = volume;
        if (volume > 0 && muted) {
            muted = false;
            localStorage.setItem(MUTE_KEY, '0');
        }
        if (volume === 0) stop();
        renderControls();
    }

    function renderControls() {
        const silent = muted || volume === 0;
        const icon = silent ? 'volume_off' : volume < 0.5 ? 'volume_down' : 'volume_up';
        document.querySelectorAll('.sound-toggle').forEach(btn => {
            btn.setAttribute('aria-pressed', String(!silent));
            btn.title = silent ? 'Sound off — click to turn on' : 'Sound on — click to mute';
            const iconEl = btn.querySelector('.material-icon');
            if (iconEl) iconEl.textContent = icon;
            btn.classList.toggle('muted', silent);
        });
        document.querySelectorAll('.sound-volume').forEach(slider => {
            const percent = Math.round((muted ? 0 : volume) * 100);
            if (document.activeElement !== slider) slider.value = percent;
            slider.style.setProperty('--fill', `${percent}%`);
            slider.setAttribute('aria-valuetext', `${percent}%`);
            slider.classList.toggle('muted', silent);
        });
    }

    // Only the next clip of each given event is loaded up front; the rest load
    // one step ahead as they come up, instead of fetching ~50 clips at once.
    function init(warmEvents = []) {
        document.querySelectorAll('.sound-toggle').forEach(btn => {
            btn.addEventListener('click', () => setMuted(!(muted || volume === 0)));
        });
        document.querySelectorAll('.sound-volume').forEach(slider => {
            slider.addEventListener('input', () => setVolume(slider.value / 100));
        });
        renderControls();
        warmEvents.forEach(event => {
            const pool = EVENTS[event] || [];
            const next = pool.length === 1 ? pool[0] : readBag(event).left.find(n => pool.includes(n));
            if (next) clip(next);
        });
    }

    return {
        init, play, playClip, stop, setMuted, setVolume,
        isMuted: () => muted, getVolume: () => volume, events: EVENTS,
    };
})();
