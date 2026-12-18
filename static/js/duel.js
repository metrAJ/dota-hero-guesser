const API_BASE = window.location.origin;
const token = localStorage.getItem('token');

const ATTRIBUTE_NAMES = { str: 'Strength', agi: 'Agility', int: 'Intelligence', all: 'Universal' };
const ATTRIBUTE_CONTAINERS = {
    str: 'strength-heroes',
    agi: 'agility-heroes',
    int: 'intelligence-heroes',
    all: 'universal-heroes'
};

let duelSocket = null;
let selectedHeroID = null;
let allHeroesList = [];
let reconnectAttempted = false;
let leavingOnPurpose = false;
let gameOver = false;
let countdownTimer = null;

let myWrongGuesses = [];
let opponentWrongGuesses = [];
let myPlayerName = null;
let opponentName = null;

// Pool state for the current phase; refreshPool() turns it into card states.
let attributeHint = null;
let guessLocked = false;
let queueTimer = null;

// Duel hint schedule (mirrors the server's backpack/outcome/attribute phases).
const BACKPACK_ROUND = 4;
const OUTCOME_ROUND = 5;
const ATTRIBUTE_ROUND = 6;

window.onload = async () => {
    if (!token) {
        window.location.href = '/login';
        return;
    }
    GameSounds.init(['matchFound', 'wrong', 'oppMiss']);
    HeroSearch.init({
        pool: '#heroes',
        enabled: () => isArenaVisible() && !gameOver && !guessLocked
    });
    showQueue();
    await fetchHeroes();
    startMatchmaking();
};

window.addEventListener('beforeunload', () => { leavingOnPurpose = true; });

function escapeHtml(value) {
    return String(value ?? '').replace(/[&<>"']/g, ch => ({
        '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'
    }[ch]));
}

function showQueue(statusText) {
    const queue = document.getElementById('queue-view');
    const game = document.getElementById('game-view');
    if (queue) queue.style.display = 'flex';
    if (game) game.style.display = 'none';
    const statusEl = document.getElementById('queue-status');
    if (statusEl && statusText) statusEl.textContent = statusText;
    startQueueTimer();
}

function showArena() {
    const queue = document.getElementById('queue-view');
    const game = document.getElementById('game-view');
    if (queue) queue.style.display = 'none';
    if (game) game.style.display = 'flex';
    stopQueueTimer();
}

function isArenaVisible() {
    const game = document.getElementById('game-view');
    return !!game && game.style.display !== 'none' && game.style.display !== '';
}

function startQueueTimer() {
    if (queueTimer) return;
    const el = document.getElementById('queue-timer');
    const started = Date.now();
    const render = () => {
        const secs = Math.floor((Date.now() - started) / 1000);
        if (el) el.textContent = `${Math.floor(secs / 60)}:${String(secs % 60).padStart(2, '0')}`;
    };
    render();
    queueTimer = setInterval(render, 1000);
}

function stopQueueTimer() {
    clearInterval(queueTimer);
    queueTimer = null;
}

function setGameMessage(text) {
    const msgEl = document.getElementById('game-message');
    if (msgEl) msgEl.textContent = text;
}

function fleeMatch() {
    leavingOnPurpose = true;
    window.location.href = '/';
}

// ---- heroes ----

async function fetchHeroes() {
    try {
        const res = await fetch(`${API_BASE}/heroes`);
        if (!res.ok) throw new Error(`status ${res.status}`);
        allHeroesList = await res.json();
        allHeroesList.sort((a, b) => a.name.localeCompare(b.name));

        Object.values(ATTRIBUTE_CONTAINERS).forEach(id => {
            const c = document.getElementById(id);
            if (c) c.innerHTML = '';
        });
        allHeroesList.forEach(h => {
            const container = document.getElementById(ATTRIBUTE_CONTAINERS[h.type]);
            if (!container) return;
            const btn = document.createElement('button');
            btn.type = 'button';
            btn.className = 'hero-card';
            btn.id = `hero-card-${h.id}`;
            btn.dataset.heroId = h.id;
            btn.dataset.name = h.name.toLowerCase();
            btn.title = h.name;

            const img = document.createElement('img');
            img.src = h.image_url;
            img.className = 'hero-img';
            img.alt = h.name;
            img.loading = 'lazy';
            btn.appendChild(img);

            const label = document.createElement('span');
            label.className = 'hero-card-name';
            label.textContent = h.name;
            btn.appendChild(label);

            btn.onclick = () => selectHero(h.id);
            container.appendChild(btn);
        });
        refreshPool();
    } catch (e) {
        console.error('Failed to fetch heroes:', e);
    }
}

function heroById(id) {
    return allHeroesList.find(h => h.id === Number(id));
}

function heroImageUrl(id) {
    return heroById(id)?.image_url || '';
}

// refreshPool applies misses, the attribute hint and the lock to every card.
function refreshPool() {
    const mine = new Set(myWrongGuesses.map(Number));
    const theirs = new Set(opponentWrongGuesses.map(Number));

    for (const [attr, containerId] of Object.entries(ATTRIBUTE_CONTAINERS)) {
        const card = document.getElementById(containerId)?.closest('.hero-group-card');
        if (card) card.classList.toggle('ruled-out', !!attributeHint && attr !== attributeHint);
    }

    document.querySelectorAll('.hero-card').forEach(btn => {
        const id = Number(btn.dataset.heroId);
        const hero = heroById(id);
        const byMe = mine.has(id);
        const byOpp = theirs.has(id) && !byMe;
        const ruledOut = !!attributeHint && hero?.type !== attributeHint;
        btn.classList.toggle('guessed', byMe || byOpp);
        btn.classList.toggle('by-opponent', byOpp);
        btn.disabled = byMe || byOpp || ruledOut || guessLocked || gameOver;
        btn.title = hero ? hero.name + (byMe ? ' (your miss)' : byOpp ? " (opponent's miss)" : '') : '';
        if (btn.disabled && Number(selectedHeroID) === id && !guessLocked) clearSelection();
    });

    const pool = document.getElementById('heroes');
    if (pool) pool.classList.toggle('pool-locked', guessLocked);
    HeroSearch.apply();
}

function selectHero(id) {
    const card = document.getElementById(`hero-card-${id}`);
    const hero = heroById(id);
    if (!card || card.disabled || !hero) return;

    document.querySelectorAll('.hero-card').forEach(el => el.classList.remove('selected'));
    card.classList.add('selected');
    selectedHeroID = id;
    const submitBtn = document.getElementById('submit');
    if (submitBtn) submitBtn.disabled = false;

    const img = document.getElementById('selected-hero-img');
    const placeholder = document.getElementById('selected-placeholder');
    const name = document.getElementById('selected-hero-name');
    const panel = document.getElementById('selected-hero');
    const gem = document.getElementById('selected-attr');
    if (img) { img.src = hero.image_url; img.alt = hero.name; img.hidden = false; }
    if (placeholder) placeholder.hidden = true;
    if (name) name.textContent = hero.name;
    if (gem) gem.className = `attr-gem attr-${hero.type}`;
    if (panel) {
        panel.classList.remove('flash');
        void panel.offsetWidth; // restart the animation
        panel.classList.add('flash', 'has-pick');
    }
}

function clearSelection() {
    selectedHeroID = null;
    document.querySelectorAll('.hero-card.selected').forEach(el => el.classList.remove('selected'));
    const submitBtn = document.getElementById('submit');
    if (submitBtn) submitBtn.disabled = true;
    const img = document.getElementById('selected-hero-img');
    const placeholder = document.getElementById('selected-placeholder');
    const name = document.getElementById('selected-hero-name');
    const panel = document.getElementById('selected-hero');
    const gem = document.getElementById('selected-attr');
    if (img) { img.hidden = true; img.removeAttribute('src'); }
    if (placeholder) placeholder.hidden = false;
    if (name) name.textContent = 'Select a hero';
    if (panel) panel.classList.remove('has-pick', 'flash', 'locked-in');
    if (gem) gem.className = 'attr-gem';
}

function setSubmitLabel(text) {
    const label = document.getElementById('submit-label');
    if (label) label.textContent = text;
}

// Purely visual: gold sweep over the pick panel when a guess is locked in.
function playLockIn() {
    const panel = document.getElementById('selected-hero');
    if (!panel) return;
    panel.classList.remove('locking');
    void panel.offsetWidth;
    panel.classList.add('locking', 'locked-in');
    setTimeout(() => panel.classList.remove('locking'), 900);
}

// ---- connection ----

function cancelMatchmaking() {
    leavingOnPurpose = true;
    if (duelSocket && duelSocket.readyState === WebSocket.OPEN) {
        duelSocket.send(JSON.stringify({ type: 'leave_queue' }));
    }
    duelSocket?.close();
    duelSocket = null;
    window.location.href = '/';
}

async function startMatchmaking() {
    try {
        const res = await fetch(`${API_BASE}/ws-ticket`, {
            method: 'POST',
            headers: { 'Authorization': `Bearer ${token}` }
        });
        if (res.status === 401) {
            localStorage.removeItem('token');
            window.location.href = '/login';
            return;
        }
        if (!res.ok) throw new Error('Ticket request failed');
        const { ticket } = await res.json();

        const wsProtocol = window.location.protocol === 'https:' ? 'wss://' : 'ws://';
        duelSocket = new WebSocket(`${wsProtocol}${window.location.host}/ws?ticket=${encodeURIComponent(ticket)}`);

        duelSocket.onmessage = event => {
            try {
                handleServerMessage(JSON.parse(event.data));
            } catch (err) {
                console.error('Bad server message:', err);
            }
        };
        duelSocket.onclose = handleSocketClose;
    } catch (e) {
        console.error(e);
        alert('Error connecting to server.');
        window.location.href = '/';
    }
}

function handleSocketClose() {
    stopCountdown();
    if (gameOver || leavingOnPurpose) return;

    const queueEl = document.getElementById('queue-view');
    const inQueue = queueEl && queueEl.style.display !== 'none';
    if (inQueue) {
        window.location.href = '/';
        return;
    }
    if (!reconnectAttempted) {
        reconnectAttempted = true;
        setGameMessage('Connection lost. Reconnecting...');
        startMatchmaking();
        return;
    }
    window.location.href = '/';
}

function submitDuelGuess() {
    if (!selectedHeroID || !duelSocket || duelSocket.readyState !== WebSocket.OPEN) return;
    duelSocket.send(JSON.stringify({ type: 'guess', hero_id: selectedHeroID }));
    const btn = document.getElementById('submit');
    if (btn) btn.disabled = true;
    playLockIn();
}

// ---- server messages ----

function handleServerMessage(msg) {
    const payload = msg.payload ?? {};
    switch (msg.type) {
        case 'waiting':
            if (typeof payload === 'string') setGameMessage(payload);
            break;

        case 'waiting_for_match':
            reconnectAttempted = false;
            showQueue(typeof payload === 'string' && payload ? payload : 'Waiting for an opponent...');
            break;

        case 'match_found':
            reconnectAttempted = false;
            myWrongGuesses = [];
            opponentWrongGuesses = [];
            myPlayerName = payload.my_name;
            opponentName = payload.opponent_name;
            document.getElementById('my-name-display').textContent = myPlayerName || 'You';
            document.getElementById('opponent-name-display').textContent = opponentName || 'Opponent';
            showArena();
            setGameMessage('Opponent found! Get ready...');
            GameSounds.play('matchFound');
            refreshPool();
            break;

        case 'phase_start':
            renderPhase(payload);
            break;

        case 'guess_locked':
            guessLocked = true;
            HeroSearch.clear();
            setSubmitLabel('Locked in');
            setGameMessage('Pick locked in. Waiting for opponent...');
            refreshPool();
            break;

        case 'phase_results': {
            stopCountdown();
            const missesBefore = [myWrongGuesses.length, opponentWrongGuesses.length];
            applyEliminatedHeroes(payload);
            playRoundSound(missesBefore);
            setGameMessage(nextRoundMessage());
            break;
        }

        case 'game_over':
            handleGameOver(payload);
            break;

        case 'error':
            setGameMessage(typeof payload === 'string' ? payload : 'Error');
            break;
    }
}

// Your own wrong guess gets a clip from the big pool; a round where only the
// opponent missed gets a taunt. Each browser picks on its own, unsynced.
function playRoundSound([myBefore, oppBefore]) {
    if (myWrongGuesses.length > myBefore) GameSounds.play('wrong');
    else if (opponentWrongGuesses.length > oppBefore) GameSounds.play('oppMiss');
}

function nextRoundMessage() {
    if (guessLocked && myWrongGuesses.map(Number).includes(Number(selectedHeroID))) {
        return 'Wrong pick. Next round starting...';
    }
    return guessLocked ? 'Next round starting...' : "Time's up. Next round starting...";
}

function renderPhase(payload) {
    const round = Number(payload.round) || 1;
    const roundEl = document.getElementById('round-display');
    if (roundEl) roundEl.textContent = `Round ${round}`;
    const labelEl = document.getElementById('phase-label');
    if (labelEl) labelEl.textContent = `Round ${round}`;
    startCountdown(Number(payload.time_limit) || 0);

    renderItemsInto('items', payload.main_items, 'No items');
    if (Array.isArray(payload.backpack_items) && payload.backpack_items.length > 0) {
        renderItemsInto('backpack', payload.backpack_items);
    } else {
        renderItemsInto('backpack', [], round >= BACKPACK_ROUND ? 'Empty' : `Locked — revealed in round ${BACKPACK_ROUND}`);
    }
    renderHints(payload);

    attributeHint = payload.hero_attribute || null;
    guessLocked = false;
    setSubmitLabel('Lock in');
    clearSelection();
    setGameMessage('Pick a hero before the time runs out!');
    applyEliminatedHeroes(payload);
}

function renderItemsInto(containerId, items, emptyText) {
    const container = document.getElementById(containerId);
    if (!container) return;
    container.innerHTML = '';
    if (!Array.isArray(items) || items.length === 0) {
        const empty = document.createElement('span');
        empty.className = 'clue-empty';
        empty.textContent = emptyText || 'Empty';
        container.appendChild(empty);
        return;
    }
    items.forEach(item => {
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

function renderHints(payload) {
    const hints = document.getElementById('hints');
    if (!hints) return;
    hints.innerHTML = '';

    if (payload.is_won !== undefined && payload.is_won !== null) {
        const chip = document.createElement('div');
        chip.className = 'hint-chip';
        chip.style.borderLeftColor = payload.is_won ? '#69f0ae' : '#ff5252';
        chip.textContent = `Dota match outcome: ${payload.is_won ? 'Win' : 'Loss'}`;
        hints.appendChild(chip);
    } else {
        hints.appendChild(lockedHint(`Match outcome — round ${OUTCOME_ROUND}`));
    }
    if (payload.hero_attribute) {
        const chip = document.createElement('div');
        chip.className = `hint-chip attr-chip-${payload.hero_attribute}`;
        chip.textContent = `Attribute: ${ATTRIBUTE_NAMES[payload.hero_attribute] || payload.hero_attribute}`;
        hints.appendChild(chip);
    } else {
        hints.appendChild(lockedHint(`Attribute — round ${ATTRIBUTE_ROUND}`));
    }
}

function startCountdown(seconds) {
    stopCountdown();
    const total = Math.max(seconds, 1);
    let left = seconds;
    const valueEl = document.getElementById('time-left');
    const clockEl = document.getElementById('clock-value');
    const fillEl = document.getElementById('phase-timer-fill');
    const render = () => {
        if (valueEl) valueEl.textContent = left;
        if (clockEl) clockEl.classList.toggle('danger', left <= 5);
        if (fillEl) fillEl.style.width = `${(left / total) * 100}%`;
    };
    render();
    countdownTimer = setInterval(() => {
        left = Math.max(0, left - 1);
        render();
        if (left === 0) stopCountdown();
    }, 1000);
}

function stopCountdown() {
    clearInterval(countdownTimer);
    countdownTimer = null;
}

function applyEliminatedHeroes(payload) {
    if (payload.wrong_guesses) {
        if (myPlayerName) myWrongGuesses = payload.wrong_guesses[myPlayerName] || [];
        if (opponentName) opponentWrongGuesses = payload.wrong_guesses[opponentName] || [];
    }
    refreshPool();
    renderMissSlots('p1-wrong-guesses', myWrongGuesses, 'mine');
    renderMissSlots('p2-wrong-guesses', opponentWrongGuesses, 'opp');
    const mine = document.getElementById('my-miss-count');
    const theirs = document.getElementById('opp-miss-count');
    if (mine) mine.textContent = myWrongGuesses.length;
    if (theirs) theirs.textContent = opponentWrongGuesses.length;
}

// Top-bar miss strip, like a pick-phase lineup: a fixed row of slots that fills
// toward the clock, so each side's newest miss sits next to the timer.
const MISS_SLOTS = 5;
const shownMissCount = { mine: 0, opp: 0 };

function renderMissSlots(containerId, heroIds, side) {
    const container = document.getElementById(containerId);
    if (!container) return;
    container.innerHTML = '';

    const recent = heroIds.slice(-MISS_SLOTS);
    const hidden = heroIds.length - recent.length;
    const isNew = heroIds.length > shownMissCount[side];
    shownMissCount[side] = heroIds.length;

    // Oldest first, empty sockets on the outer edge.
    const slots = [];
    for (let i = recent.length; i < MISS_SLOTS; i++) slots.push(emptyMissSlot());
    recent.forEach((id, i) => slots.push(missSlot(id, isNew && i === recent.length - 1)));
    if (hidden > 0) slots.unshift(moreMissesChip(heroIds.slice(0, hidden)));

    // Mine fills left-to-right toward the clock; the opponent's mirrors it.
    (side === 'opp' ? slots.reverse() : slots).forEach(el => container.appendChild(el));
}

function missSlot(heroId, fresh) {
    const hero = heroById(heroId);
    const slot = document.createElement('div');
    slot.className = `miss-slot filled attr-${hero?.type || 'none'}` + (fresh ? ' fresh' : '');
    slot.title = hero?.name || '';

    const frame = document.createElement('div');
    frame.className = 'miss-portrait';
    const img = document.createElement('img');
    img.src = hero?.image_url || '';
    img.alt = hero?.name || '';
    frame.appendChild(img);

    const name = document.createElement('div');
    name.className = 'miss-name';
    name.textContent = hero?.name || '?';

    slot.append(frame, name);
    return slot;
}

function emptyMissSlot() {
    const slot = document.createElement('div');
    slot.className = 'miss-slot';
    const frame = document.createElement('div');
    frame.className = 'miss-portrait';
    const name = document.createElement('div');
    name.className = 'miss-name';
    name.innerHTML = '&nbsp;';
    slot.append(frame, name);
    return slot;
}

function moreMissesChip(olderIds) {
    const chip = document.createElement('div');
    chip.className = 'miss-more';
    chip.textContent = `+${olderIds.length}`;
    chip.title = olderIds.map(id => heroById(id)?.name || '?').join(', ');
    return chip;
}

function handleGameOver(payload) {
    gameOver = true;
    stopCountdown();
    HeroSearch.clear();
    refreshPool();

    let statusText;
    let won = false;
    switch (payload.reason) {
        case 'opponent_disconnected':
            statusText = 'You won! Opponent disconnected.';
            won = true;
            break;
        case 'draw':
            statusText = 'Draw. Nobody guessed the hero in time.';
            break;
        case 'aborted':
            statusText = 'Match closed.';
            break;
        default:
            if (payload.winner_name && payload.winner_name === myPlayerName) {
                statusText = 'You won! You guessed the hero.';
                won = true;
            } else if (payload.winner_name) {
                statusText = `You lost! ${payload.winner_name} guessed first.`;
            } else {
                statusText = 'Match completed!';
            }
    }
    if (payload.reason === 'draw') GameSounds.play('draw');
    else if (won) GameSounds.play('duelWin');
    else if (payload.reason !== 'aborted') GameSounds.play('lose');
    showEndScreen(statusText, won, payload.hero_id);
    duelSocket?.close();
}

function showEndScreen(statusText, won, correctHeroId) {
    const overlay = document.getElementById('end-screen');
    const message = document.getElementById('end-message');
    const icon = document.getElementById('end-icon');
    if (!overlay) return;

    const color = won ? '#69f0ae' : '#ff5252';
    const hero = heroById(correctHeroId);
    icon.innerHTML = '';
    if (hero) {
        const img = document.createElement('img');
        img.src = hero.image_url;
        img.alt = hero.name;
        img.style.cssText = `width: 120px; border-radius: 8px; border: 4px solid ${color}; box-shadow: 0 0 40px ${color}cc;` +
            (won ? '' : ' filter: grayscale(100%);');
        icon.appendChild(img);
    }
    message.innerHTML =
        `<span style="color: ${color}; font-size: 32px; font-weight: bold; text-shadow: 0 2px 4px rgba(0,0,0,0.8);">${escapeHtml(statusText)}</span>` +
        `<br><span style="font-size: 16px; margin-top: 12px; display: block; color: white;">The hero was: ${escapeHtml(hero?.name || '?')}</span>`;
    overlay.classList.add('visible');
}
