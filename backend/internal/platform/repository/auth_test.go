package repository

import (
	"context"
	"database/sql"
	"errors"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
	"sync"
	"testing"
	"time"
)

type codeSink struct {
	mu   sync.Mutex
	code string
}

func (m *codeSink) SendCode(_ context.Context, _, _, code string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.code = code
	return nil
}
func enableMailFixture(t *testing.T, db *sql.DB, actor string) {
	t.Helper()
	if actor == "" {
		actor = service.NewID()
		reviewExec(t, db, `INSERT INTO platform_accounts(id,email,name) VALUES($1,'fixture-mail-admin@example.test','Mail Fixture')`, actor)
	}
	reviewExec(t, db, `INSERT INTO platform_mail_settings(singleton,version,enabled,verification_required,address,host,username,sender,implicit_tls,updated_by)
	VALUES(true,1,true,false,'','','','',false,$1)`, actor)
}
func TestPostgresEmailCodeSingleUseAndReset(t *testing.T) {
	db := workspaceTestDB(t)
	enableMailFixture(t, db, "")
	sink := &codeSink{}
	store := &AuthStore{DB: db}
	s := &service.AuthService{Store: store, Mailer: sink, Secret: []byte("test-only-secret-test-only-secret")}
	ctx := context.Background()
	c, e := s.RequestCode(ctx, "person@example.test", "register", "local")
	if e != nil {
		t.Fatal(e)
	}
	code := sink.code
	_, _, e = s.Register(ctx, "person@example.test", "Name", "long-password", "not-a-code", c.ID)
	if e == nil {
		t.Fatal("bad code accepted")
	}
	var attempts int
	if e = db.QueryRow(`SELECT attempts FROM platform_email_challenges WHERE id=$1`, c.ID).Scan(&attempts); e != nil || attempts != 1 {
		t.Fatalf("attempt not committed %d %v", attempts, e)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	tokens := make(chan string, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, tok, err := s.Register(ctx, "person@example.test", "Name", "long-password", code, c.ID)
			results <- err
			if err == nil {
				tokens <- tok
			}
		}()
	}
	wg.Wait()
	close(results)
	ok := 0
	for err := range results {
		if err == nil {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("successful registrations %d", ok)
	}
	tok := <-tokens
	if _, e = s.Me(ctx, tok); e != nil {
		t.Fatal(e)
	}
	reset, e := s.RequestCode(ctx, "person@example.test", "reset_password", "local")
	if e != nil {
		t.Fatal(e)
	}
	if e = s.ResetPassword(ctx, "person@example.test", sink.code, reset.ID, "new-long-password"); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Me(ctx, tok); e == nil {
		t.Fatal("reset retained old session")
	}
	if _, _, e = s.Login(ctx, "person@example.test", "password", "new-long-password", "", "", "local"); e != nil {
		t.Fatal(e)
	}
}
func TestPostgresResendInvalidatesOldCodeAndAttemptLimit(t *testing.T) {
	db := workspaceTestDB(t)
	enableMailFixture(t, db, "")
	sink := &codeSink{}
	s := &service.AuthService{Store: &AuthStore{DB: db}, Mailer: sink, Secret: []byte("test-only-secret-test-only-secret")}
	ctx := context.Background()
	old, e := s.RequestCode(ctx, "resend@example.test", "register", "other")
	if e != nil {
		t.Fatal(e)
	}
	if old.ResendAfter != 60 {
		t.Fatalf("resend receipt is %d seconds; want 60", old.ResendAfter)
	}
	oldCode := sink.code
	if _, e = s.RequestCode(ctx, "resend@example.test", "register", "other"); e == nil {
		t.Fatal("resend throttle missing")
	}
	if _, e = db.Exec(`UPDATE platform_email_challenges SET sent_at=now()-interval '60 seconds' WHERE id=$1`, old.ID); e != nil {
		t.Fatal(e)
	}
	c, e := s.RequestCode(ctx, "resend@example.test", "register", "other")
	if e != nil {
		t.Fatal(e)
	}
	right := sink.code
	if _, _, e = s.Register(ctx, "resend@example.test", "Name", "", oldCode, old.ID); e == nil {
		t.Fatal("old code accepted")
	}
	for range 5 {
		if _, _, err := s.Register(ctx, "resend@example.test", "Name", "", "bad-code", c.ID); err == nil {
			t.Fatal("bad code accepted")
		}
	}
	if _, _, e = s.Register(ctx, "resend@example.test", "Name", "", right, c.ID); e == nil {
		t.Fatal("attempt exhausted code accepted")
	}
}
func TestPostgresDistributedRateLimit(t *testing.T) {
	db := workspaceTestDB(t)
	s := &AuthStore{DB: db}
	ctx := context.Background()
	for range 2 {
		if e := s.Allow(ctx, "test", 2, time.Minute); e != nil {
			t.Fatal(e)
		}
	}
	if e := (&AuthStore{DB: db}).Allow(ctx, "test", 2, time.Minute); e == nil {
		t.Fatal("shared limit missing")
	}
}
func TestPasswordSessionRejectsPreResetHash(t *testing.T) {
	db := workspaceTestDB(t)
	enableMailFixture(t, db, "")
	sink := &codeSink{}
	store := &AuthStore{DB: db}
	s := &service.AuthService{Store: store, Mailer: sink, Secret: []byte("test-only-secret-test-only-secret")}
	ctx := context.Background()
	c, e := s.RequestCode(ctx, "reset-race@example.test", "register", "source")
	if e != nil {
		t.Fatal(e)
	}
	a, _, e := s.Register(ctx, "reset-race@example.test", "User", "old-password", sink.code, c.ID)
	if e != nil {
		t.Fatal(e)
	}
	old, e := store.FindAccount(ctx, a.Email)
	if e != nil {
		t.Fatal(e)
	}
	c, e = s.RequestCode(ctx, a.Email, "reset_password", "source")
	if e != nil {
		t.Fatal(e)
	}
	if e = s.ResetPassword(ctx, a.Email, sink.code, c.ID, "new-password"); e != nil {
		t.Fatal(e)
	}
	if _, e = store.PasswordSession(ctx, a.Email, old.PasswordHash, service.HashToken("old"), time.Now().Add(time.Hour)); e == nil {
		t.Fatal("old password signed session after reset")
	}
	fresh, e := store.FindAccount(ctx, a.Email)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = store.PasswordSession(ctx, a.Email, fresh.PasswordHash, service.HashToken("new"), time.Now().Add(time.Hour)); e != nil {
		t.Fatal(e)
	}
}

func TestUnverifiedMailboxRecoveryRevokesPreclaimCredentials(t *testing.T) {
	db := workspaceTestDB(t)
	enableMailFixture(t, db, "")
	sink := &codeSink{}
	store := &AuthStore{DB: db}
	s := &service.AuthService{Store: store, Mailer: sink, Secret: []byte("test-only-secret-test-only-secret")}
	ctx := context.Background()
	a, oldToken, e := s.RegisterWithPassword(ctx, "preclaim@example.test", "Preclaim", "attacker-password", "test")
	if e != nil {
		t.Fatal(e)
	}
	if a.EmailVerified {
		t.Fatal("unverified trusted")
	}
	oldHash := a.PasswordHash
	c, e := s.RequestCode(ctx, a.Email, "login", "test")
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = s.Login(ctx, a.Email, "code", "", sink.code, c.ID, "test"); e == nil {
		t.Fatal("OTP login retained preclaim credentials")
	}
	var n int
	if e = db.QueryRow(`SELECT count(*) FROM platform_sessions WHERE account_id=$1`, a.ID).Scan(&n); e != nil || n != 1 {
		t.Fatalf("OTP unexpectedly issued session %d %v", n, e)
	}
	c, e = s.RequestCode(ctx, a.Email, "reset_password", "test")
	if e != nil {
		t.Fatal(e)
	}
	if e = s.ResetPassword(ctx, a.Email, sink.code, c.ID, "owner-new-password", "test"); e != nil {
		t.Fatal(e)
	}
	current, e := store.FindAccount(ctx, a.Email)
	if e != nil || !current.EmailVerified {
		t.Fatalf("verification missing %v %+v", e, current)
	}
	if _, e = s.Me(ctx, oldToken); e == nil {
		t.Fatal("old session survived verification")
	}
	if _, _, e = s.Login(ctx, a.Email, "password", "attacker-password", "", "", "test"); e == nil {
		t.Fatal("old password survived verification")
	}
	if _, e = store.PasswordSession(ctx, a.Email, oldHash, service.HashToken("late-old-session"), time.Now().Add(time.Hour)); e == nil {
		t.Fatal("racing preclaim hash issued session")
	}
	if _, _, e = s.Login(ctx, a.Email, "password", "owner-new-password", "", "", "test"); e != nil {
		t.Fatal(e)
	}
	if _, _, e = s.RegisterWithPassword(ctx, a.Email, "Another", "replacement-password", "other"); e == nil {
		t.Fatal("existing verified account overwritten")
	}
}

type testCodeMailer func(context.Context, string, string, string) error

func (f testCodeMailer) SendCode(ctx context.Context, email, purpose, code string) error {
	return f(ctx, email, purpose, code)
}

func TestPostgresEmailCodeSendRetryFencesConcurrentAttempts(t *testing.T) {
	db := workspaceTestDB(t)
	enableMailFixture(t, db, "")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	const email = "cooldown@example.test"
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	defer once.Do(func() { close(release) })
	s := &service.AuthService{Store: &AuthStore{DB: db},
		Mailer: testCodeMailer(func(context.Context, string, string, string) error {
			close(started)
			<-release
			return context.DeadlineExceeded // Delivery may or may not have happened.
		}),
		Secret: []byte("test-only-secret-test-only-secret"),
	}
	result := make(chan error, 1)
	go func() {
		_, err := s.RequestCode(ctx, email, "register", "local")
		result <- err
	}()
	select {
	case <-started:
	case err := <-result:
		t.Fatalf("first send failed before entering SMTP: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	var retry *service.EmailCodeRetry
	_, err := s.RequestCode(ctx, email, "register", "local")
	if !errors.As(err, &retry) || retry.Cause.Code != "resend_too_soon" || retry.Seconds <= 1 {
		t.Fatalf("in-flight send was not protected: %v", err)
	}
	once.Do(func() { close(release) })
	select {
	case err = <-result:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if !errors.As(err, &retry) || retry.Cause.Code != "email_delivery_failed" || retry.Seconds != 1 {
		t.Fatalf("unknown delivery did not return a one-second retry: %v", err)
	}
	var afterFailure time.Duration
	var delay float64
	if err = db.QueryRow(`SELECT extract(epoch FROM send_retry_at-consumed_at) FROM platform_email_challenges WHERE email=$1 AND sent_at IS NULL`, email).Scan(&delay); err != nil {
		t.Fatal(err)
	}
	afterFailure = time.Duration(delay * float64(time.Second))
	if afterFailure < time.Second-time.Millisecond || afterFailure > time.Second+time.Millisecond {
		t.Fatalf("failure cooldown = %v, want 1s", afterFailure)
	}
	reviewExec(t, db, `UPDATE platform_email_challenges SET send_retry_at=now()-interval '1 second', created_at=now()-interval '2 seconds' WHERE email=$1`, email)
	s.Mailer = &codeSink{}
	receipt, err := s.RequestCode(ctx, email, "register", "local")
	if err != nil || receipt.ResendAfter != 60 {
		t.Fatalf("retry after failure: interval=%d err=%v", receipt.ResendAfter, err)
	}
	_, err = s.RequestCode(ctx, email, "register", "local")
	if !errors.As(err, &retry) || retry.Cause.Code != "resend_too_soon" || retry.Seconds <= 30 || retry.Seconds > 60 {
		t.Fatalf("success cooldown missing: %v", err)
	}
}
