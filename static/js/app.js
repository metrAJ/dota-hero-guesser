const API_BASE = window.location.origin;
let token = localStorage.getItem('token');
let currentRoundID = null;
let selectedHeroID = null;
let heroCache = null;
const MAX_ATTEMPTS = 5;
const ATTR_NAMES = { 'str': 'Strength', 'agi': 'Agility', 'int': 'Intelligence', 'all': 'Universal' };


window.onload = () => {
    const path = window.location.pathname;

   
    if (!token && !path.includes('login')) {
        window.location.href = '/login';
        return;
    }

    if (path.includes('login')) {

        if (token) window.location.href = '/';
    } else if (path.includes('game')) {
       
        loadGame();
    } else {
       
        loadStats();
        loadTopPlayers();
    }
};


async function handleLogin() {
    const username = document.getElementById('username').value;
    const password = document.getElementById('password').value;
    const msgEl = document.getElementById('auth-message');
    
    if(!username || !password) {
        msgEl.textContent = 'Enter username and password';
        return;
    }

    try {
        const res = await fetch(`${API_BASE}/login`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ username, password })
        });
        
        if (!res.ok) {
            msgEl.textContent = await res.text();
            return;
        }
        
        const data = await res.json();
        token = data.token;
        localStorage.setItem('token', token);
        window.location.href = '/'; 
    } catch(e) {
        msgEl.textContent = 'Error connecting to server';
    }
}

async function handleRegister() {
    const username = document.getElementById('username').value;
    const password = document.getElementById('password').value;
    const msgEl = document.getElementById('auth-message');
    
    if(!username || !password) {
        msgEl.textContent = 'Enter username and password';
        return;
    }

    try {
        const res = await fetch(`${API_BASE}/register`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ username, password })
        });
        
        if (!res.ok) {
            msgEl.textContent = await res.text();
            return;
        }
        
        const data = await res.json();
        msgEl.style.color = 'var(--md-sys-color-primary)';
        msgEl.textContent = data.message || 'Epic! Now log in.';
        setTimeout(() => msgEl.style.color = 'var(--md-sys-color-error)', 3000);
    } catch(e) {
        msgEl.textContent = 'Error connecting to server';
    }
}

function handleLogout() {
    localStorage.removeItem('token');
    token = null;
    window.location.href = '/login'; 
}


async function loadStats() {
    try {
        const res = await fetch(`${API_BASE}/stats`, {
            headers: { 'Authorization': `Bearer ${token}` }
        });
        if(res.status === 401) { handleLogout(); return; }
        const stats = await res.json();
        document.getElementById('user-stats').innerHTML = `
            <div style="font-size: 18px; margin-bottom: 12px;">Player: <span style="color: var(--md-sys-color-on-background)">${stats.name}</span></div>
            <div style="display: flex; gap: 24px; justify-content: center;">
                <div>Wins: <br><span class="stats-value" style="color: #69f0ae">${stats.wins}</span></div>
                <div>Losses: <br><span class="stats-value" style="color: #ff5252">${stats.losses}</span></div>
            </div>
        `;
    } catch(e) {
        const el = document.getElementById('user-stats');
        if(el) el.innerHTML = '<span style="color: var(--md-sys-color-error)">Error loading stats</span>';
    }
}

async function loadTopPlayers() {
    try {
        const res = await fetch(`${API_BASE}/top-players`);
        if (!res.ok) throw new Error();
        const players = await res.json();
        const container = document.getElementById('top-players');
        
        if (!container) return;

        if(players.length === 0) {
            container.innerHTML = 'No players yet';
            return;
        }

        container.innerHTML = players.map((p, i) => `
            <div class="player-row">
                <span><strong>#${i+1}</strong> ${p.username}</span>
                <span style="color: var(--md-sys-color-primary)">${p.wins} wins</span>
            </div>
        `).join('');
    } catch(e) {
        const el = document.getElementById('top-players');
        if(el) el.textContent = 'Error loading top players';
    }
}

function startGame() {
    window.location.href = '/game'; 
}

function goHome() {
    window.location.href = '/'; 
}


async function loadGame() {
    try {
        const res = await fetch(`${API_BASE}/round`, {
            headers: { 'Authorization': `Bearer ${token}` }
        });
        if(res.status === 401) { handleLogout(); return; }
        const game = await res.json();
        
        updateAttempts(game.attempts);

        currentRoundID = game.round_id;
        const roundEl = document.getElementById('round-display');
        if (roundEl && currentRoundID) roundEl.textContent = `Round #${currentRoundID}`;
        loadScore();
        document.getElementById('game-message').textContent = game.message || '';
        
        displayItems(game.main_items, 'items');
        
        if (game.backpack_items && game.backpack_items !== "[]" && game.backpack_items.length > 0) {
            displayItems(game.backpack_items, 'backpack');
        } else {
            const lockedText = (game.attempts || 0) >= 2 ? 'Empty' : 'Locked — revealed after 2 wrong guesses';
            document.getElementById('backpack').innerHTML = `<span class="clue-empty">${lockedText}</span>`;
        }
        
        displayHints(game);

        if (game.status && game.status !== 'playing') {
            showEndScreen(game.status, game.correct_hero);
        } else {
            hideEndScreen();
        }

        loadHeroes(game.hero_attribute);
        
        clearSelection();

    } catch(e) {
        console.error(e);
        const msgEl = document.getElementById('game-message');
        if(msgEl) msgEl.textContent = 'Error loading game';
    }
}

function displayItems(items, containerID) {
    const container = document.getElementById(containerID);
    if (!container) return;
    container.innerHTML = '';
    if(!items || items.length === 0) return;
    
    items.forEach(item => {
        const img = document.createElement('img');
        img.src = item.image_url;
        img.className = 'item-img';
        img.title = item.name;
        container.appendChild(img);
    });
}

function displayHints(game) {
    const hints = document.getElementById('hints');
    if (!hints) return;
    hints.innerHTML = '';
    
    if (game.is_won !== undefined) {
        const wonText = game.is_won ? 'Win' : 'Loss';
        const color = game.is_won ? '#69f0ae' : '#ff5252';
        hints.innerHTML += `<div class="hint-chip" style="border-left: 3px solid ${color}">Dota Match Outcome: ${wonText}</div>`;
    } else {
        hints.innerHTML += `<div class="hint-chip hint-locked"><span class="material-icon">lock</span> Match outcome — after 1 wrong guess</div>`;
    }
    if (game.hero_attribute) {
        const attrName = ATTR_NAMES[game.hero_attribute] || game.hero_attribute;
        hints.innerHTML += `<div class="hint-chip attr-chip-${game.hero_attribute}">Attribute: ${attrName}</div>`;
    } else {
        hints.innerHTML += `<div class="hint-chip hint-locked"><span class="material-icon">lock</span> Attribute — after 3 wrong guesses</div>`;
    }
}

function updateAttempts(attempts) {
    if (attempts === undefined) return;
    const attemptsEl = document.getElementById('attempts-display');
    if (attemptsEl) attemptsEl.innerText = `Attempts: ${attempts}`;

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
        const res = await fetch(`${API_BASE}/stats`, {
            headers: { 'Authorization': `Bearer ${token}` }
        });
        if (!res.ok) return;
        const stats = await res.json();
        winsEl.textContent = stats.wins;
        lossesEl.textContent = stats.losses;
    } catch(e) { /* score is decorative; ignore */ }
}

// Wrong guesses are remembered per round so they can be greyed out in the pool.
function getGuessedHeroes(roundID) {
    try {
        return JSON.parse(sessionStorage.getItem(`guessed-${roundID}`) || '[]');
    } catch(e) { return []; }
}

function addGuessedHero(roundID, heroID) {
    const guessed = getGuessedHeroes(roundID);
    if (!guessed.includes(heroID)) guessed.push(heroID);
    sessionStorage.setItem(`guessed-${roundID}`, JSON.stringify(guessed));
}

async function loadHeroes(attributeHint) {
    try {
        if (!heroCache) {
            const res = await fetch(`${API_BASE}/heroes`);
            if (!res.ok) throw new Error();
            heroCache = await res.json();
        }
        
        const groups = { str: [], agi: [], int: [], all: [] };
        heroCache.forEach(h => { if(groups[h.type]) groups[h.type].push(h); });
        
        Object.keys(groups).forEach(key => {
            groups[key].sort((a, b) => a.name.localeCompare(b.name));
        });

        const guessed = getGuessedHeroes(currentRoundID);
        renderHeroGroup('group-str', 'strength-heroes', groups.str, attributeHint === 'str' || !attributeHint, guessed);
        renderHeroGroup('group-agi', 'agility-heroes', groups.agi, attributeHint === 'agi' || !attributeHint, guessed);
        renderHeroGroup('group-int', 'intelligence-heroes', groups.int, attributeHint === 'int' || !attributeHint, guessed);
        renderHeroGroup('group-uni', 'universal-heroes', groups.all, attributeHint === 'all' || !attributeHint, guessed);

        const search = document.getElementById('hero-search');
        if (search && search.value) filterHeroes(search.value);
        
    } catch(e) {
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

function filterHeroes(query) {
    const q = query.trim().toLowerCase();
    const pool = document.getElementById('heroes');
    if (pool) pool.classList.toggle('searching', q.length > 0);
    document.querySelectorAll('.hero-card').forEach(card => {
        card.classList.toggle('match', q.length > 0 && card.dataset.name.includes(q));
    });
}

// Enter in the search box picks the first available match.
function handleSearchKey(event) {
    if (event.key !== 'Enter') return;
    const first = document.querySelector('.hero-card.match:not(:disabled)');
    if (first) first.click();
}

async function submitGuess() {
    if(!selectedHeroID) return;
    playLockIn();
    
    try {
        const res = await fetch(`${API_BASE}/round`, {
            method: 'POST',
            headers: {
                'Authorization': `Bearer ${token}`,
                'Content-Type': 'application/json'
            },
            body: JSON.stringify({ round_id: currentRoundID, guess_id: selectedHeroID })
        });
        
        const game = await res.json();
        if (!res.ok) {
            alert('Error submitting: ' + (game.message || 'Unknown error'));
            return;
        }
        updateAttempts(game.attempts);
        if (game.status !== 'won') addGuessedHero(currentRoundID, selectedHeroID);


        if (game.status && game.status !== 'playing') {
            showEndScreen(game.status, game.correct_hero);
        } else {
            if (game.message) {
                showToast(game.message); 
            }
            loadGame();
        }
    } catch(e) {
        console.error('Error submitting result', e);
    }
}

function showEndScreen(status, correctHero) {
    const overlay = document.getElementById('end-screen');
    const message = document.getElementById('end-message');
    const icon = document.getElementById('end-icon');
    
    if (!overlay) return;

    if (status === 'won') {
        icon.innerHTML = '<span class="material-icon" style="color: #69f0ae; font-size: 64px;">verified</span>';
        message.innerHTML = `You won!<br><span style="color: var(--md-sys-color-primary); font-size: 20px; font-weight: normal;">Correct answer: ${correctHero || ''}</span>`;
    } else {
        icon.innerHTML = '<span class="material-icon" style="color: #ff5252; font-size: 64px;">cancel</span>';
        message.innerHTML = `You were wrong!<br><span style="color: var(--md-sys-color-primary); font-size: 20px; font-weight: normal;">The hero was: ${correctHero || ''}</span>`;
    }
    
    overlay.classList.add('visible');
}

function hideEndScreen() {
    const overlay = document.getElementById('end-screen');
    if (overlay) overlay.classList.remove('visible');
}

function startNewRound() {
    hideEndScreen();
    loadGame(); 
}

function showToast(message) {
    const toast = document.getElementById('toast-message');
    if (!toast) return;
    
    toast.innerHTML = `<span class="material-icon" style="vertical-align: middle; margin-right: 8px;">error</span>${message}`;
    toast.classList.add('show');
    
    // Automatically hide it after 3 seconds
    setTimeout(() => {
        toast.classList.remove('show');
    }, 3000);
}
