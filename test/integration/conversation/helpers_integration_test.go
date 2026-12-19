//go:build integration

package conversation_integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"fim/app/conversation/rpc/logic"
	"fim/app/conversation/rpc/model"
	convpb "fim/app/conversation/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/outbox"
	"fim/pkg/rpcboot"
)

var integrationTestTopics = []string{
	logic.TopicIMMessage,
	logic.TopicIMEvent,
	"im.event.dlq",
	"fim.conversation.test",
}

var nextTestID int64 = 100000

func allocID() int64 { return atomic.AddInt64(&nextTestID, 1) }

// openIntegrationDB connects to FIM_TEST_MYSQL_DSN and migrates conversation
// tables plus the shared outbox table. Tests skip when the DSN is absent.
func openIntegrationDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("FIM_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("FIM_TEST_MYSQL_DSN not set; skipping real MySQL conversation integration test")
	}
	db, sqlDB, err := rpcboot.OpenMySQL(dsn)
	if err != nil {
		t.Fatalf("open mysql: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.Conversation{}, &model.ConversationMember{}, &model.Message{}, &outbox.Row{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	clearIntegrationDB(t, db)
	t.Cleanup(func() { clearIntegrationDB(t, db) })
	return db
}

func clearIntegrationDB(t *testing.T, db *gorm.DB) {
	t.Helper()
	session := db.Session(&gorm.Session{AllowGlobalUpdate: true})
	for _, table := range []any{&model.Message{}, &model.ConversationMember{}, &model.Conversation{}} {
		if err := session.Delete(table).Error; err != nil {
			t.Fatalf("cleanup %T: %v", table, err)
		}
	}
	if err := db.Where("topic IN ?", integrationTestTopics).Delete(&outbox.Row{}).Error; err != nil {
		t.Fatalf("cleanup outbox: %v", err)
	}
}

type memCache struct {
	mu      sync.Mutex
	lastSeq map[uint64]int64
	deleted []uint64
}

func newMemCache() *memCache { return &memCache{lastSeq: map[uint64]int64{}} }

func (c *memCache) GetLastSeq(_ context.Context, id uint64) (int64, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.lastSeq[id]
	return v, ok, nil
}

func (c *memCache) SetLastSeq(_ context.Context, id, seq int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lastSeq[uint64(id)] = seq
	return nil
}

func (c *memCache) DelLastSeq(_ context.Context, id uint64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.lastSeq, id)
	c.deleted = append(c.deleted, id)
	return nil
}

func (c *memCache) deletedCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.deleted)
}

type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func newTestClock() *testClock {
	return &testClock{now: time.Now().Truncate(time.Millisecond)}
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type serviceFixture struct {
	db    *gorm.DB
	store *model.GormStore
	svc   *logic.Service
	cache *memCache
	clock *testClock
}

func newServiceFixture(t *testing.T, mod func(*logic.Options)) *serviceFixture {
	t.Helper()
	db := openIntegrationDB(t)
	store := model.NewGormStore(db)
	cache := newMemCache()
	clock := newTestClock()
	opts := logic.Options{
		Store: store,
		Cache: cache,
		IDs:   allocID,
		Now:   clock.Now,
		Limits: logic.Limits{
			TextMaxLen: 20, HistoryPageSize: 2, HistoryPageMax: 3,
			SyncMaxConvs: 2, SyncMaxPerConv: 2, RecallWindow: 2 * time.Minute, EditWindow: 2 * time.Minute, PageMaxSize: 2,
		},
		Producer: "conversation",
	}
	if mod != nil {
		mod(&opts)
	}
	svc, err := logic.New(opts)
	if err != nil {
		t.Fatalf("logic.New: %v", err)
	}
	return &serviceFixture{db: db, store: store, svc: svc, cache: cache, clock: clock}
}

func textBody(t *testing.T, text string) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		t.Fatalf("marshal text: %v", err)
	}
	return raw
}

func mustNoErr(t *testing.T, err error, what string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
}

func mustCode(t *testing.T, err error, code errno.Code) {
	t.Helper()
	if got := errno.CodeOf(err); got != code {
		t.Fatalf("error code=%d want=%d err=%v", got, code, err)
	}
}

func mustTrue(t *testing.T, ok bool, format string, args ...any) {
	t.Helper()
	if !ok {
		t.Fatalf(format, args...)
	}
}

func mustErrIs(t *testing.T, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("error=%v want %v", err, target)
	}
}

func sendText(t *testing.T, svc *logic.Service, convID, senderID int64, clientID, text string) *convpb.SendMessageResp {
	t.Helper()
	resp, err := svc.SendMessage(context.Background(), &convpb.SendMessageReq{
		ConversationID: convID, SenderID: senderID, ClientMsgID: clientID,
		MsgType: 1, Content: textBody(t, text),
	})
	mustNoErr(t, err, "send text")
	return resp
}

func createSingle(t *testing.T, svc *logic.Service, userID, peerID int64) int64 {
	t.Helper()
	resp, err := svc.CreateSingleConversation(context.Background(), &convpb.CreateSingleConversationReq{
		UserID: userID, PeerUserID: peerID,
	})
	mustNoErr(t, err, "create single conversation")
	return resp.ConversationID
}

type sentRecord struct {
	Topic string
	Key   string
	Value []byte
}

// flakySender is an outbox.Sender test double that can simulate a Kafka broker
// outage, selective topic failure, and recovery.
type flakySender struct {
	mu         sync.Mutex
	down       bool
	failTopics map[string]bool
	attempts   int
	sleep      time.Duration
	sent       []sentRecord
}

func newFlakySender() *flakySender {
	return &flakySender{failTopics: map[string]bool{}}
}

func (s *flakySender) setDown(down bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.down = down
}

func (s *flakySender) failTopic(topic string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failTopics[topic] = true
}

func (s *flakySender) setSleep(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sleep = d
}

func (s *flakySender) Send(_ context.Context, topic, key string, value []byte) error {
	s.mu.Lock()
	s.attempts++
	fail := s.down || s.failTopics[topic]
	delay := s.sleep
	s.mu.Unlock()
	if delay > 0 {
		time.Sleep(delay)
	}
	if fail {
		return errors.New("kafka unavailable")
	}
	s.mu.Lock()
	s.sent = append(s.sent, sentRecord{
		Topic: topic, Key: key, Value: append([]byte(nil), value...),
	})
	s.mu.Unlock()
	return nil
}

func (s *flakySender) attemptsCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.attempts
}

func (s *flakySender) sentTo(topic string) []sentRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []sentRecord
	for _, rec := range s.sent {
		if rec.Topic == topic {
			out = append(out, rec)
		}
	}
	return out
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}
