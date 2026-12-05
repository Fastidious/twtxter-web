// Package events carries live updates to the users they concern: each of
// a user's open event streams gets every event published for them.
package events

import "sync"

// Event is one server-sent event: a name from internal/api and its
// payload.
type Event struct {
	Name string
	Data any
}

// Hub fans events out to subscribers.
type Hub struct {
	mu   sync.Mutex
	subs map[int64]map[chan Event]struct{}
}

// New returns an empty Hub.
func New() *Hub { return &Hub{subs: map[int64]map[chan Event]struct{}{}} }

// buffer is how many events a slow stream may fall behind before it
// misses some; the client then catches up on its next refetch.
const buffer = 64

// Subscribe returns a channel of the user's events, and a function that
// stops them.
func (h *Hub) Subscribe(userID int64) (<-chan Event, func()) {
	ch := make(chan Event, buffer)
	h.mu.Lock()
	if h.subs[userID] == nil {
		h.subs[userID] = map[chan Event]struct{}{}
	}
	h.subs[userID][ch] = struct{}{}
	h.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			h.mu.Lock()
			delete(h.subs[userID], ch)
			if len(h.subs[userID]) == 0 {
				delete(h.subs, userID)
			}
			h.mu.Unlock()
		})
	}
}

// Publish sends an event to every stream the user has open, dropping it
// for any that are full.
func (h *Hub) Publish(userID int64, e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs[userID] {
		select {
		case ch <- e:
		default:
		}
	}
}

// Close ends every stream the user has open: their channels close. For an
// account disabled or deleted, whose open tabs mustn't hear any more.
func (h *Hub) Close(userID int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs[userID] {
		close(ch)
	}
	delete(h.subs, userID)
}

// Listening reports whether the user has a stream open.
func (h *Hub) Listening(userID int64) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs[userID]) > 0
}

// Listeners lists the users with a stream open.
func (h *Hub) Listeners() []int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]int64, 0, len(h.subs))
	for id := range h.subs {
		out = append(out, id)
	}
	return out
}
