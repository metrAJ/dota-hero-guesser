const API_BASE = window.location.origin;
let token = localStorage.getItem('token');
let currentRoundID = null;
let selectedHeroID = null;
let heroesCache = null;

const ATTRIBUTE_NAMES = { str: 'Strength', agi: 'Agility', int: 'Intelligence', all: 'Universal' };

window.onload = () => {
    const path = window.location.pathname;

    if (path.startsWith('/login')) {
        if (token) {
            window.location.href = '/';
            return;
        }
        initLoginForm();
        renderHeroStrip();
        return;
    }
    if (!token) {
        window.location.href = '/login';
        return;
    }
    if (path.startsWith('/game')) {
        GameSounds.init(['wrong']);
        HeroSearch.init({
            pool: '#heroes',
            enabled: () => !document.getElementById('end-screen')?.classList.contains('visible')
        });
        loadGame();
    } else {
        loadDashboard();
    }
};

// ---- helpers ----

function escapeHtml(value) {
    return String(value ?? '').replace(/[&<>"']/g, ch => ({
        '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'
    }[ch]));
}

// apiFetch calls the API with the session token. It logs out on 401 and
// throws an Error carrying the server's message for any other failure.
async function apiFetch(path, options = {}) {
    const headers = { ...(options.headers || {}) };
    if (token) headers['Authorization'] = `Bearer ${token}`;
    const res = await fetch(`${API_BASE}${path}`, { ...options, headers });
    if (res.status === 401 && token) {
        handleLogout();
        throw new Error('Session expired');
    }
    if (!res.ok) {
        const text = (await res.text()).trim();
        const err = new Error(text || `Request failed (${res.status})`);
        err.status = res.status;
        throw err;
    }
    return res.json();
}

// ---- auth ----

// The login fields sit in a <form>, so Enter submits it; nothing to bind here
// beyond clearing a stale message once the user edits a field.
function initLoginForm() {
    const clear = () => { document.getElementById('auth-message').textContent = ''; };
    document.getElementById('username')?.addEventListener('input', clear);
    document.getElementById('password')?.addEventListener('input', clear);
}

// Faded wall of hero portraits behind the login card.
async function renderHeroStrip() {
    const strip = document.getElementById('hero-strip');
    if (!strip) return;
    try {
        const heroes = shuffled(await apiFetch('/heroes'));
        strip.innerHTML = '';
        heroes.slice(0, 60).forEach((h, i) => {
            const img = document.createElement('img');
            img.src = h.image_url;
            img.alt = '';
            img.loading = 'lazy';
            img.style.animationDelay = `${(i % 12) * 0.08}s`;
            strip.appendChild(img);
        });
    } catch (e) { /* decoration only */ }
}

function shuffled(list) {
    const a = list.slice();
    for (let i = a.length - 1; i > 0; i--) {
        const j = Math.floor(Math.random() * (i + 1));
        [a[i], a[j]] = [a[j], a[i]];
    }
    return a;
}

function readCredentials() {
    const username = document.getElementById('username').value.trim();
    const password = document.getElementById('password').value;
    const msgEl = document.getElementById('auth-message');
    msgEl.classList.remove('ok');
    if (!username || !password) {
        msgEl.textContent = 'Enter username and password';
        return null;
    }
    return { username, password, msgEl };
}

async function postCredentials(path, creds) {
    const res = await fetch(`${API_BASE}${path}`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ username: creds.username, password: creds.password })
    });
    if (!res.ok) {
        throw new Error((await res.text()).trim() || 'Request failed');
    }
    return res.json();
}

async function handleLogin() {
    const creds = readCredentials();
    if (!creds) return;
    try {
        const data = await postCredentials('/login', creds);
        token = data.token;
        localStorage.setItem('token', token);
        window.location.href = '/';
    } catch (e) {
        creds.msgEl.textContent = e instanceof TypeError ? 'Error connecting to server' : e.message;
    }
}

async function handleRegister() {
    const creds = readCredentials();
    if (!creds) return;
    try {
        const data = await postCredentials('/register', creds);
        creds.msgEl.classList.add('ok');
        creds.msgEl.textContent = data.message || 'Account created. Now log in.';
    } catch (e) {
        creds.msgEl.textContent = e instanceof TypeError ? 'Error connecting to server' : e.message;
    }
}

function handleLogout() {
    localStorage.removeItem('token');
    token = null;
    window.location.href = '/login';
}

// ---- dashboard ----

async function loadDashboard() {
    const [stats] = await Promise.all([loadStats(), loadTopPlayers()]);
    if (stats) markCurrentPlayer(stats.name);
}

async function loadStats() {
    try {
        const stats = await apiFetch('/stats');
        const wins = Number(stats.wins) || 0;
        const losses = Number(stats.losses) || 0;
        const played = wins + losses;
        const rate = played ? Math.round((wins / played) * 100) : 0;
        setText('player-name', stats.name || 'Player');
        setText('stat-wins', wins);
        setText('stat-losses', losses);
        setText('stat-rate', played ? `${rate}%` : '—');
        const bar = document.getElementById('stat-rate-bar');
        if (bar) bar.style.width = `${rate}%`;
        return stats;
    } catch (e) {
        const el = document.getElementById('user-stats');
        if (el) { el.textContent = 'Could not load your stats.'; el.hidden = false; }
        return null;
    }
}

function setText(id, value) {
    const el = document.getElementById(id);
    if (el) el.textContent = value;
}

async function loadTopPlayers() {
    const list = document.getElementById('top-players');
    if (!list) return;
    try {
        const players = await apiFetch('/top-players');
        list.innerHTML = '';
        if (players.length === 0) {
            list.innerHTML = '<li class="leader-empty">No players yet — be the first!</li>';
            return;
        }
        const top = Math.max(...players.map(p => Number(p.wins) || 0), 1);
        players.forEach((p, i) => {
            const wins = Number(p.wins) || 0;
            const li = document.createElement('li');
            li.className = 'leader-row' + (i < 3 ? ` rank-${i + 1}` : '');
            li.dataset.name = p.username;
            li.style.setProperty('--share', `${(wins / top) * 100}%`);

            const rank = document.createElement('span');
            rank.className = 'leader-rank';
            rank.textContent = i + 1;
            const name = document.createElement('span');
            name.className = 'leader-name';
            name.textContent = p.username;
            const score = document.createElement('span');
            score.className = 'leader-wins';
            score.innerHTML = `<b>${wins}</b> ${wins === 1 ? 'win' : 'wins'}`;

            li.append(rank, name, score);
            list.appendChild(li);
        });
    } catch (e) {
        list.innerHTML = '<li class="leader-empty">Could not load the leaderboard.</li>';
    }
}

function markCurrentPlayer(name) {
    document.querySelectorAll('.leader-row').forEach(row => {
        row.classList.toggle('is-me', row.dataset.name === name);
    });
}

function startGame() {
    window.location.href = '/game';
}

function goHome() {
    window.location.href = '/';
}

// ---- solo game ----

const MAX_ATTEMPTS = 5;

async function loadGame() {
    const msgEl = document.getElementById('game-message');
    try {
        const game = await apiFetch('/round');
        renderGame(game);
        loadScore();
        await loadHeroes(game.hero_attribute);
    } catch (e) {
        if (!msgEl) return;
        msgEl.textContent = e.status === 404 ? e.message : 'Error loading game';
        console.error(e);
    }
}

function renderGame(game) {
    setAttempts(game.attempts);
    currentRoundID = game.round_id;
    const roundEl = document.getElementById('round-display');
    if (roundEl && currentRoundID) roundEl.textContent = `Round #${currentRoundID}`;
    document.getElementById('game-message').textContent = game.message || '';

    displayItems(game.main_items, 'items');
    if (game.backpack_items && game.backpack_items.length > 0) {
        displayItems(game.backpack_items, 'backpack');
    } else {
        const empty = document.createElement('span');
        empty.className = 'clue-empty';
        empty.textContent = (game.attempts || 0) >= 2 ? 'Empty' : 'Locked — revealed after 2 wrong guesses';
        document.getElementById('backpack').replaceChildren(empty);
    }
    displayHints(game);

    if (game.status && game.status !== 'playing') {
        showEndScreen(game.status, game.correct_hero);
    } else {
        hideEndScreen();
    }
    clearSelection();
}

function setAttempts(attempts) {
    if (attempts === undefined) return;
    const attemptsEl = document.getElementById('attempts-display');
    if (attemptsEl) attemptsEl.textContent = `Attempts: ${attempts}`;

    const triesLeft = document.getElementById('tries-left');
    if (triesLeft) {
        const left = Math.max(MAX_ATTEMPTS - attempts, 0);
        triesLeft.textContent = left;
        triesLeft.parentElement.classList.toggle('danger', left <= 1);
    }

    const pips = document.getElementById('attempt-pips');
    if (pips) {
        pips.innerHTML = '';
        for (let i = 0; i < MAX_ATTEMPTS; i++) {
            const pip = document.createElement('span');
            pip.className = 'attempt-pip' + (i < attempts ? ' used' : '');
            pips.appendChild(pip);
        }
    }
}

async function loadScore() {
    const winsEl = document.getElementById('score-wins');
    const lossesEl = document.getElementById('score-losses');
    if (!winsEl || !lossesEl) return;
    try {
        const stats = await apiFetch('/stats');
        winsEl.textContent = Number(stats.wins) || 0;
        lossesEl.textContent = Number(stats.losses) || 0;
    } catch (e) { /* score is decorative; ignore */ }
}

function displayItems(items, containerID) {
    const container = document.getElementById(containerID);
    if (!container) return;
    container.innerHTML = '';
    (items || []).forEach(item => {
        const img = document.createElement('img');
        img.src = item.image_url;
        img.className = 'item-img';
        img.title = item.name;
        img.alt = item.name;
        container.appendChild(img);
    });
}

function lockedHint(text) {
    const chip = document.createElement('div');
    chip.className = 'hint-chip hint-locked';
    const icon = document.createElement('span');
    icon.className = 'material-icon';
    icon.textContent = 'lock';
    chip.append(icon, ' ' + text);
    return chip;
}

function displayHints(game) {
    const hints = document.getElementById('hints');
    if (!hints) return;
    hints.innerHTML = '';

    if (game.is_won !== undefined) {
        const chip = document.createElement('div');
        chip.className = 'hint-chip';
        chip.style.borderLeft = `3px solid ${game.is_won ? '#69f0ae' : '#ff5252'}`;
        chip.textContent = `Dota Match Outcome: ${game.is_won ? 'Win' : 'Loss'}`;
        hints.appendChild(chip);
    } else {
        hints.appendChild(lockedHint('Match outcome — after 1 wrong guess'));
    }
    if (game.hero_attribute) {
        const chip = document.createElement('div');
        chip.className = `hint-chip attr-chip-${game.hero_attribute}`;
        chip.textContent = `Attribute: ${ATTRIBUTE_NAMES[game.hero_attribute] || game.hero_attribute}`;
        hints.appendChild(chip);
    } else {
        hints.appendChild(lockedHint('Attribute — after 3 wrong guesses'));
    }
}

// Wrong guesses are remembered per round so they can be greyed out in the pool.
function getGuessedHeroes(roundID) {
    try {
        return JSON.parse(sessionStorage.getItem(`guessed-${roundID}`) || '[]');
    } catch (e) { return []; }
}

function addGuessedHero(roundID, heroID) {
    const guessed = getGuessedHeroes(roundID);
    if (!guessed.includes(heroID)) guessed.push(heroID);
    sessionStorage.setItem(`guessed-${roundID}`, JSON.stringify(guessed));
}

async function loadHeroes(attributeHint) {
    try {
        if (!heroesCache) {
            heroesCache = await apiFetch('/heroes');
        }
        const groups = { str: [], agi: [], int: [], all: [] };
        heroesCache.forEach(h => { if (groups[h.type]) groups[h.type].push(h); });
        Object.values(groups).forEach(list => list.sort((a, b) => a.name.localeCompare(b.name)));

        const show = attr => !attributeHint || attributeHint === attr;
        const guessed = getGuessedHeroes(currentRoundID);
        renderHeroGroup('group-str', 'strength-heroes', groups.str, show('str'), guessed);
        renderHeroGroup('group-agi', 'agility-heroes', groups.agi, show('agi'), guessed);
        renderHeroGroup('group-int', 'intelligence-heroes', groups.int, show('int'), guessed);
        renderHeroGroup('group-uni', 'universal-heroes', groups.all, show('all'), guessed);

        HeroSearch.apply();
    } catch (e) {
        console.error('Heroes loading error', e);
    }
}

// Groups ruled out by the attribute hint stay visible but greyed out and unclickable.
function renderHeroGroup(cardId, listId, heroes, show, guessed) {
    const card = document.getElementById(cardId);
    const list = document.getElementById(listId);
    if (!card || !list) return;
    list.innerHTML = '';

    if (heroes.length === 0) {
        card.style.display = 'none';
        return;
    }
    card.style.display = '';
    card.classList.toggle('ruled-out', !show);
    heroes.forEach(hero => {
        const isGuessed = guessed.includes(hero.id);
        const btn = document.createElement('button');
        btn.type = 'button';
        btn.className = 'hero-card' + (isGuessed ? ' guessed' : '');
        btn.dataset.heroId = hero.id;
        btn.dataset.name = hero.name.toLowerCase();
        btn.title = hero.name + (isGuessed ? ' (already guessed)' : '');
        btn.disabled = !show || isGuessed;

        const img = document.createElement('img');
        img.src = hero.image_url;
        img.className = 'hero-img';
        img.alt = hero.name;
        img.loading = 'lazy';
        btn.appendChild(img);

        const label = document.createElement('span');
        label.className = 'hero-card-name';
        label.textContent = hero.name;
        btn.appendChild(label);

        btn.onclick = () => selectHero(hero, btn);
        list.appendChild(btn);
    });
}

function selectHero(hero, cardElement) {
    document.querySelectorAll('.hero-card').forEach(el => el.classList.remove('selected'));
    cardElement.classList.add('selected');
    selectedHeroID = hero.id;
    document.getElementById('submit').disabled = false;

    const img = document.getElementById('selected-hero-img');
    const placeholder = document.getElementById('selected-placeholder');
    const name = document.getElementById('selected-hero-name');
    const panel = document.getElementById('selected-hero');
    if (img) { img.src = hero.image_url; img.alt = hero.name; img.hidden = false; }
    if (placeholder) placeholder.hidden = true;
    if (name) name.textContent = hero.name;
    const gem = document.getElementById('selected-attr');
    if (gem) gem.className = `attr-gem attr-${hero.type}`;
    if (panel) {
        panel.classList.remove('flash');
        void panel.offsetWidth; // restart the animation
        panel.classList.add('flash', 'has-pick');
    }
}

// Purely visual: gold sweep over the pick panel when a guess is locked in.
function playLockIn() {
    const panel = document.getElementById('selected-hero');
    if (!panel) return;
    panel.classList.remove('locking');
    void panel.offsetWidth;
    panel.classList.add('locking');
    setTimeout(() => panel.classList.remove('locking'), 900);
}

function clearSelection() {
    selectedHeroID = null;
    const submit = document.getElementById('submit');
    if (submit) submit.disabled = true;
    const img = document.getElementById('selected-hero-img');
    const placeholder = document.getElementById('selected-placeholder');
    const name = document.getElementById('selected-hero-name');
    const panel = document.getElementById('selected-hero');
    if (img) { img.hidden = true; img.removeAttribute('src'); }
    if (placeholder) placeholder.hidden = false;
    if (name) name.textContent = 'Select a hero';
    if (panel) panel.classList.remove('has-pick', 'flash');
    const gem = document.getElementById('selected-attr');
    if (gem) gem.className = 'attr-gem';
}

async function submitGuess() {
    if (!selectedHeroID || !currentRoundID) return;
    const submitBtn = document.getElementById('submit');
    submitBtn.disabled = true;
    playLockIn();

    const guessID = selectedHeroID;
    try {
        const game = await apiFetch('/round', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ round_id: currentRoundID, guess_id: guessID })
        });
        setAttempts(game.attempts);
        if (game.status !== 'won') addGuessedHero(currentRoundID, guessID);
        playGuessSound(game);
        if (game.status && game.status !== 'playing') {
            loadScore();
            showEndScreen(game.status, game.correct_hero);
            return;
        }
        if (game.message) showToast(game.message);
        renderGame(game);
        await loadHeroes(game.hero_attribute);
    } catch (e) {
        submitBtn.disabled = false;
        showToast(e.message || 'Could not submit guess');
        console.error('Error submitting guess', e);
    }
}

// Every wrong guess (including the last one) gets a clip from the big pool;
// a correct guess gets an announcer line for how fast it was found.
function playGuessSound(game) {
    if (game.status === 'won') {
        const attempts = Number(game.attempts) || 0;
        GameSounds.play(`win${Math.min(attempts, MAX_ATTEMPTS - 1)}`);
    } else {
        GameSounds.play('wrong');
    }
}

function showEndScreen(status, correctHero) {
    const overlay = document.getElementById('end-screen');
    const message = document.getElementById('end-message');
    const icon = document.getElementById('end-icon');
    if (!overlay) return;

    const won = status === 'won';
    icon.innerHTML = won
        ? '<span class="material-icon" style="color: #69f0ae; font-size: 64px;">verified</span>'
        : '<span class="material-icon" style="color: #ff5252; font-size: 64px;">cancel</span>';
    const label = won ? 'Correct answer' : 'The hero was';
    message.innerHTML = `${won ? 'You won!' : 'You were wrong!'}<br><span style="color: var(--md-sys-color-primary); font-size: 20px; font-weight: normal;">${label}: ${escapeHtml(correctHero)}</span>`;
    overlay.classList.add('visible');
}

function hideEndScreen() {
    document.getElementById('end-screen')?.classList.remove('visible');
}

function startNewRound() {
    hideEndScreen();
    loadGame();
}

let toastTimer = null;

function showToast(message) {
    const toast = document.getElementById('toast-message');
    if (!toast) return;
    toast.innerHTML = '<span class="material-icon" style="vertical-align: middle; margin-right: 8px;">error</span>';
    toast.appendChild(document.createTextNode(message));
    toast.classList.add('show');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => toast.classList.remove('show'), 3000);
}
