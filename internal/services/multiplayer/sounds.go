package multiplayer

import (
	"math/rand"
	"time"
)

// Duel sounds are chosen here, once per event, and the clip name is sent in
// the broadcast so both players hear the same clip at the same moment.
// Names match files in static/sounds/ (without .mp3).
var (
	// A round where at least one player missed (and nobody won).
	roundMissSounds = []string{
		"ow", "wisp-deny", "silenced", "oy-oy-oy", "ai-ai-ai", "sad-trombone",
		"wan-bu-liao-la", "ni-qi-bu-qi", "next-level-play", "shallow-graved",
		"wheres-your-stun", "history-of-dota", "eshche-razok", "otkloneniia",
		"wait-for-it", "to-hell", "first-blood", "ceb", "lakad-matataag",
		"brutal-savage-rekt", "easiest-money", "ehto-gg", "hell-and-back",
		"look-at-it-go", "web-of-lies", "illusion", "you-fail", "womp-womp",
		"dota-is-dying", "waow", "tiny-anger", "chin-chopper", "is-that-for-me",
		"invoker-laugh", "sniper-laugh", "windranger-laugh", "dark-willow-laugh",
		"slark-laugh", "slardar-laugh", "hehehe", "two-ez",
	}
	// The duel ended with a winner: both players hear the winner's fanfare.
	duelWinSounds = []string{"godlike", "lakad-matataag", "easiest-money", "brutal-savage-rekt"}
	drawSounds    = []string{"ceb"}
)

// soundBag plays every clip of a pool once, in random order, before any clip
// repeats. Each match has its own bags; only the match's event loop uses them.
type soundBag struct {
	rng  *rand.Rand
	left map[*[]string][]string
	last map[*[]string]string
}

func newSoundBag() *soundBag {
	return &soundBag{
		rng:  rand.New(rand.NewSource(time.Now().UnixNano())),
		left: make(map[*[]string][]string),
		last: make(map[*[]string]string),
	}
}

func (b *soundBag) pick(pool *[]string) string {
	if len(*pool) == 0 {
		return ""
	}
	if len(*pool) == 1 {
		return (*pool)[0]
	}
	left := b.left[pool]
	if len(left) == 0 {
		left = append([]string(nil), (*pool)...)
		b.rng.Shuffle(len(left), func(i, j int) { left[i], left[j] = left[j], left[i] })
		// Don't start a new cycle with the clip that ended the last one.
		if left[0] == b.last[pool] {
			left = append(left[1:], left[0])
		}
	}
	name := left[0]
	b.left[pool] = left[1:]
	b.last[pool] = name
	return name
}
