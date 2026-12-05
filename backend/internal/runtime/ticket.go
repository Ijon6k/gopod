package runtime

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

type terminalTicket struct {
	containerID string
	isAdmin     bool
	expiresAt   time.Time
}

// TerminalTicketManager manages short-lived, single-use tickets for container WebSocket exec sessions.
type TerminalTicketManager struct {
	mu      sync.Mutex
	tickets map[string]terminalTicket
	ttl     time.Duration
}

// NewTerminalTicketManager creates a new TerminalTicketManager instance.
func NewTerminalTicketManager(ttl time.Duration) *TerminalTicketManager {
	tm := &TerminalTicketManager{
		tickets: make(map[string]terminalTicket),
		ttl:     ttl,
	}
	go tm.cleanupLoop()
	return tm
}

// IssueTicket issues a short-lived single-use ticket for a non-admin caller.
func (m *TerminalTicketManager) IssueTicket(containerID string) (string, error) {
	return m.IssueTicketWithRole(containerID, false)
}

// IssueTicketWithRole issues a short-lived single-use ticket recording whether
// the requester holds admin privileges.
func (m *TerminalTicketManager) IssueTicketWithRole(containerID string, isAdmin bool) (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	ticket := "tkt_" + hex.EncodeToString(b)

	m.mu.Lock()
	defer m.mu.Unlock()
	m.tickets[ticket] = terminalTicket{
		containerID: containerID,
		isAdmin:     isAdmin,
		expiresAt:   time.Now().Add(m.ttl),
	}
	return ticket, nil
}

// ValidateAndConsume validates the ticket and removes it immediately (single-use).
func (m *TerminalTicketManager) ValidateAndConsume(ticket, containerID string) bool {
	ok, _ := m.ValidateAndConsumeWithRole(ticket, containerID)
	return ok
}

// ValidateAndConsumeWithRole validates the ticket, removes it immediately, and
// returns whether it was valid along with the issuer's admin flag.
func (m *TerminalTicketManager) ValidateAndConsumeWithRole(ticket, containerID string) (bool, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	t, exists := m.tickets[ticket]
	if !exists {
		return false, false
	}
	delete(m.tickets, ticket) // single-use: consumed immediately

	if time.Now().After(t.expiresAt) {
		return false, false
	}
	return t.containerID == containerID || containerID == "", t.isAdmin
}

func (m *TerminalTicketManager) cleanupLoop() {
	ticker := time.NewTicker(time.Minute)
	for range ticker.C {
		m.mu.Lock()
		now := time.Now()
		for k, v := range m.tickets {
			if now.After(v.expiresAt) {
				delete(m.tickets, k)
			}
		}
		m.mu.Unlock()
	}
}
