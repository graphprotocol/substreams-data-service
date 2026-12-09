package sidecar

import (
	"fmt"
	"math/big"
	"sync"
	"time"

	"github.com/graphprotocol/substreams-data-service/horizon"
	"github.com/graphprotocol/substreams-data-service/internal/session"
	commonv1 "github.com/graphprotocol/substreams-data-service/pb/graph/substreams/data_service/common/v1"
	"github.com/streamingfast/eth-go"
)

// SessionState represents the state of a payment session
type SessionState int

const (
	SessionStateActive SessionState = iota
	SessionStatePaused
	SessionStateEnded
)

// Session represents an active payment session
type Session struct {
	mu sync.RWMutex

	ID        string
	State     SessionState
	CreatedAt time.Time
	UpdatedAt time.Time
	EndedAt   *time.Time
	EndReason commonv1.EndReason

	// Escrow account details
	Payer       eth.Address
	Receiver    eth.Address // Service provider
	DataService eth.Address

	// collectionID is the session's own RAV lineage, derived from ID.
	collectionID horizon.CollectionID

	// authRAV is the zero-value RAV0 used only for the x-sds-rav data-plane header.
	authRAV *horizon.SignedRAV

	// CurrentRAV is the last priced RAV this sidecar signed; nil until the first one.
	CurrentRAV *horizon.SignedRAV

	// Usage tracking
	BlocksProcessed  uint64
	BytesTransferred uint64
	Requests         uint64
	TotalCost        *big.Int

	// Baseline usage snapshot for determining "usage since last RAV".
	// Provider-side logic uses this to decide when to request a new RAV.
	baselineBlocks uint64
	baselineBytes  uint64
	baselineReqs   uint64
	baselineCost   *big.Int

	// Price configuration (set by provider)
	PricePerBlock *big.Int
	PricePerByte  *big.Int
	PricingConfig *PricingConfig
}

// NewSession creates a new session with a generated ID
func NewSession(payer, receiver, dataService eth.Address) *Session {
	return &Session{
		ID:            session.GenerateID(),
		State:         SessionStateActive,
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
		Payer:         payer,
		Receiver:      receiver,
		DataService:   dataService,
		TotalCost:     big.NewInt(0),
		baselineCost:  big.NewInt(0),
		PricePerBlock: big.NewInt(0),
	}
}

// NewSessionWithID creates a new session with a specific ID.
func NewSessionWithID(id string, payer, receiver, dataService eth.Address) *Session {
	return &Session{
		ID:            id,
		State:         SessionStateActive,
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
		Payer:         payer,
		Receiver:      receiver,
		DataService:   dataService,
		TotalCost:     big.NewInt(0),
		baselineCost:  big.NewInt(0),
		PricePerBlock: big.NewInt(0),
	}
}

// AddUsage adds usage to the session and returns the updated total cost
func (s *Session) AddUsage(blocks, bytes, requests uint64, cost *big.Int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.BlocksProcessed += blocks
	s.BytesTransferred += bytes
	s.Requests += requests
	if cost != nil {
		s.TotalCost = new(big.Int).Add(s.TotalCost, cost)
	}
	s.UpdatedAt = time.Now()
}

// UsageDeltaSinceBaseline returns the usage accrued since the baseline snapshot.
func (s *Session) UsageDeltaSinceBaseline() (blocks, bytes, requests uint64, cost *big.Int) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.BlocksProcessed >= s.baselineBlocks {
		blocks = s.BlocksProcessed - s.baselineBlocks
	}
	if s.BytesTransferred >= s.baselineBytes {
		bytes = s.BytesTransferred - s.baselineBytes
	}
	if s.Requests >= s.baselineReqs {
		requests = s.Requests - s.baselineReqs
	}

	cost = new(big.Int).Sub(s.TotalCost, s.baselineCost)
	if cost.Sign() < 0 {
		cost = big.NewInt(0)
	}

	return
}

// MarkBaseline sets the baseline snapshot to the current accumulated usage.
func (s *Session) MarkBaseline() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.baselineBlocks = s.BlocksProcessed
	s.baselineBytes = s.BytesTransferred
	s.baselineReqs = s.Requests
	s.baselineCost = new(big.Int).Set(s.TotalCost)
}

// GetUsage returns a copy of the current usage
func (s *Session) GetUsage() *commonv1.Usage {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return &commonv1.Usage{
		BlocksProcessed:  s.BlocksProcessed,
		BytesTransferred: s.BytesTransferred,
		Requests:         s.Requests,
		Cost:             commonv1.GRTFromBigInt(s.TotalCost),
	}
}

// SetCredential sets the session's collection ID and the RAV0 used for the data-plane header.
func (s *Session) SetCredential(collectionID horizon.CollectionID, authRAV *horizon.SignedRAV) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.collectionID = collectionID
	s.authRAV = authRAV
}

// CollectionID returns the session's collection ID.
func (s *Session) CollectionID() horizon.CollectionID {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.collectionID
}

// AuthRAV returns the RAV0 used for the data-plane header.
func (s *Session) AuthRAV() *horizon.SignedRAV {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.authRAV
}

// SetRAV updates the current RAV
func (s *Session) SetRAV(rav *horizon.SignedRAV) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.CurrentRAV = rav
	s.UpdatedAt = time.Now()
}

// GetRAV returns the current RAV
func (s *Session) GetRAV() *horizon.SignedRAV {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.CurrentRAV
}

// End marks the session as ended
func (s *Session) End(reason commonv1.EndReason) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	s.State = SessionStateEnded
	s.EndedAt = &now
	s.EndReason = reason
	s.UpdatedAt = now
}

// IsActive returns true if the session is active
func (s *Session) IsActive() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.State == SessionStateActive
}

// SetPricingConfig sets the pricing configuration for the session
func (s *Session) SetPricingConfig(config *PricingConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.PricingConfig = config
	if config != nil {
		if !config.PricePerBlock.IsZero() {
			s.PricePerBlock = config.PricePerBlock.BigInt()
		}
		if !config.PricePerByte.IsZero() {
			s.PricePerByte = config.PricePerByte.BigInt()
		}
	}
}

// CalculateUsageCost calculates the cost for given usage using session's pricing config
func (s *Session) CalculateUsageCost(blocksProcessed, bytesTransferred uint64) *big.Int {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.PricingConfig != nil {
		return s.PricingConfig.CalculateUsageCost(blocksProcessed, bytesTransferred).BigInt()
	}

	// Fallback to manual calculation
	total := big.NewInt(0)
	if s.PricePerBlock != nil {
		blockCost := new(big.Int).Mul(s.PricePerBlock, big.NewInt(int64(blocksProcessed)))
		total.Add(total, blockCost)
	}
	if s.PricePerByte != nil {
		byteCost := new(big.Int).Mul(s.PricePerByte, big.NewInt(int64(bytesTransferred)))
		total.Add(total, byteCost)
	}
	return total
}

// ToSessionInfo converts to proto SessionInfo
func (s *Session) ToSessionInfo() *commonv1.SessionInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return &commonv1.SessionInfo{
		SessionId: s.ID,
		EscrowAccount: &commonv1.EscrowAccount{
			Payer:       commonv1.AddressFromEth(s.Payer),
			Receiver:    commonv1.AddressFromEth(s.Receiver),
			DataService: commonv1.AddressFromEth(s.DataService),
		},
		CurrentRav:       HorizonSignedRAVToProto(s.CurrentRAV),
		AccumulatedUsage: s.GetUsage(),
		PricingConfig:    commonv1.PricingConfigFromNative(s.PricingConfig),
	}
}

// SessionManager manages active sessions
type SessionManager struct {
	mu       sync.RWMutex
	sessions map[string]*Session
}

// NewSessionManager creates a new session manager
func NewSessionManager() *SessionManager {
	return &SessionManager{
		sessions: make(map[string]*Session),
	}
}

// Create creates and stores a new session
func (sm *SessionManager) Create(payer, receiver, dataService eth.Address) *Session {
	session := NewSession(payer, receiver, dataService)

	sm.mu.Lock()
	sm.sessions[session.ID] = session
	sm.mu.Unlock()

	return session
}

// CreateWithID creates and stores a new session under a specific ID.
func (sm *SessionManager) CreateWithID(id string, payer, receiver, dataService eth.Address) (*Session, error) {
	if id == "" {
		return nil, fmt.Errorf("session id is required")
	}

	sm.mu.Lock()
	defer sm.mu.Unlock()

	if _, exists := sm.sessions[id]; exists {
		return nil, fmt.Errorf("session already exists: %s", id)
	}

	session := NewSessionWithID(id, payer, receiver, dataService)
	sm.sessions[session.ID] = session
	return session, nil
}

// Get retrieves a session by ID
func (sm *SessionManager) Get(id string) (*Session, error) {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	session, ok := sm.sessions[id]
	if !ok {
		return nil, fmt.Errorf("session not found: %s", id)
	}
	return session, nil
}

// Delete removes a session
func (sm *SessionManager) Delete(id string) {
	sm.mu.Lock()
	delete(sm.sessions, id)
	sm.mu.Unlock()
}

// GetActive returns all active sessions
func (sm *SessionManager) GetActive() []*Session {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	var active []*Session
	for _, s := range sm.sessions {
		if s.IsActive() {
			active = append(active, s)
		}
	}
	return active
}

// Count returns the number of sessions
func (sm *SessionManager) Count() int {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	return len(sm.sessions)
}
