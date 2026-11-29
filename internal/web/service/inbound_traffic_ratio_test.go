package service

import (
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// newRatioTestInbound creates an inbound with the given billing multiplier.
func newRatioTestInbound(t *testing.T, tag string, port int, ratio float64) *model.Inbound {
	t.Helper()
	inbound := &model.Inbound{
		UserId:       1,
		Tag:          tag,
		Enable:       true,
		Port:         port,
		Protocol:     model.VLESS,
		TrafficRatio: ratio,
		Settings:     `{"clients":[],"decryption":"none"}`,
	}
	if err := database.GetDB().Create(inbound).Error; err != nil {
		t.Fatalf("create inbound %s: %v", tag, err)
	}
	return inbound
}

// newRatioTestClient creates a client record attached to one inbound, the
// shape the traffic poller and the ratio resolver both work from.
func newRatioTestClient(t *testing.T, email string, inbound *model.Inbound) {
	t.Helper()
	rec := &model.ClientRecord{
		Email:    email,
		SubID:    "sub-" + email,
		UUID:     "33333333-4444-5555-6666-777777777777",
		Password: "pw",
		Auth:     "auth",
		Enable:   true,
	}
	if err := database.GetDB().Create(rec).Error; err != nil {
		t.Fatalf("create client %s: %v", email, err)
	}
	if err := database.GetDB().Create(&model.ClientInbound{
		ClientId:  rec.Id,
		InboundId: inbound.Id,
	}).Error; err != nil {
		t.Fatalf("link client %s: %v", email, err)
	}
	if err := database.GetDB().Create(&xray.ClientTraffic{Email: email}).Error; err != nil {
		t.Fatalf("create traffic row %s: %v", email, err)
	}
}

// The traffic multiplier is the point of this fork: a client on an inbound
// with ratio 2 has to be billed for twice the bytes it moved. The poll path
// used to load the ratios and throw them away, so every client was charged
// raw bytes.
func TestAddClientTrafficAppliesTheInboundMultiplier(t *testing.T) {
	dbDir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dbDir)
	dbtest.InitDB(t, filepath.Join(dbDir, "x-ui.db"))

	inbound := newRatioTestInbound(t, "ratio-vless-1", 22001, 2)
	newRatioTestClient(t, "ratio@example.com", inbound)

	svc := &InboundService{}
	err := svc.addClientTraffic(database.GetDB(), []*xray.ClientTraffic{
		{Email: "ratio@example.com", Up: 1000, Down: 500},
	})
	if err != nil {
		t.Fatalf("add client traffic: %v", err)
	}

	var row xray.ClientTraffic
	if err := database.GetDB().Where("email = ?", "ratio@example.com").First(&row).Error; err != nil {
		t.Fatalf("read traffic row: %v", err)
	}
	if row.Up != 2000 || row.Down != 1000 {
		t.Fatalf("billed traffic up=%d down=%d, want up=2000 down=1000 (ratio 2)", row.Up, row.Down)
	}
}

// An inbound left at the default multiplier bills raw bytes.
func TestAddClientTrafficWithoutMultiplierBillsRaw(t *testing.T) {
	dbDir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dbDir)
	dbtest.InitDB(t, filepath.Join(dbDir, "x-ui.db"))

	inbound := newRatioTestInbound(t, "ratio-vless-2", 22002, 1)
	newRatioTestClient(t, "raw@example.com", inbound)

	svc := &InboundService{}
	err := svc.addClientTraffic(database.GetDB(), []*xray.ClientTraffic{
		{Email: "raw@example.com", Up: 1000, Down: 500},
	})
	if err != nil {
		t.Fatalf("add client traffic: %v", err)
	}

	var row xray.ClientTraffic
	if err := database.GetDB().Where("email = ?", "raw@example.com").First(&row).Error; err != nil {
		t.Fatalf("read traffic row: %v", err)
	}
	if row.Up != 1000 || row.Down != 500 {
		t.Fatalf("billed traffic up=%d down=%d, want the raw up=1000 down=500", row.Up, row.Down)
	}
}

// A client with no resolvable inbound bills raw too: a legacy row must not
// be charged at an arbitrary multiplier.
func TestAddClientTrafficWithoutInboundBillsRaw(t *testing.T) {
	dbDir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dbDir)
	dbtest.InitDB(t, filepath.Join(dbDir, "x-ui.db"))

	if err := database.GetDB().Create(&xray.ClientTraffic{Email: "orphan@example.com"}).Error; err != nil {
		t.Fatalf("create traffic row: %v", err)
	}

	svc := &InboundService{}
	err := svc.addClientTraffic(database.GetDB(), []*xray.ClientTraffic{
		{Email: "orphan@example.com", Up: 700, Down: 300},
	})
	if err != nil {
		t.Fatalf("add client traffic: %v", err)
	}

	var row xray.ClientTraffic
	if err := database.GetDB().Where("email = ?", "orphan@example.com").First(&row).Error; err != nil {
		t.Fatalf("read traffic row: %v", err)
	}
	if row.Up != 700 || row.Down != 300 {
		t.Fatalf("billed traffic up=%d down=%d, want the raw up=700 down=300", row.Up, row.Down)
	}
}

// The multiplier resolves to the lowest inbound id an email is attached to,
// so one client on several inbounds bills deterministically.
func TestLoadInboundTrafficRatiosByEmailPicksTheLowestInbound(t *testing.T) {
	dbDir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dbDir)
	dbtest.InitDB(t, filepath.Join(dbDir, "x-ui.db"))

	first := newRatioTestInbound(t, "ratio-vless-a", 22011, 2)
	second := newRatioTestInbound(t, "ratio-vless-b", 22012, 5)
	newRatioTestClient(t, "multi@example.com", first)
	if err := database.GetDB().Create(&model.ClientInbound{
		ClientId:  1,
		InboundId: second.Id,
	}).Error; err != nil {
		t.Fatalf("link second inbound: %v", err)
	}

	ratios, err := loadInboundTrafficRatiosByEmail(database.GetDB(), []string{"multi@example.com"})
	if err != nil {
		t.Fatalf("load ratios: %v", err)
	}
	if ratios["multi@example.com"] != 2 {
		t.Fatalf("ratio = %v, want the lowest inbound's 2", ratios["multi@example.com"])
	}
}

// scaleTrafficBytes clamps at the same ceiling as every other counter and
// treats an invalid multiplier as raw.
func TestScaleTrafficBytes(t *testing.T) {
	if got := scaleTrafficBytes(1000, 2); got != 2000 {
		t.Fatalf("scaled = %d, want 2000", got)
	}
	if got := scaleTrafficBytes(1000, 0); got != 1000 {
		t.Fatalf("scaled with a zero ratio = %d, want the raw 1000", got)
	}
	if got := scaleTrafficBytes(1000, -3); got != 1000 {
		t.Fatalf("scaled with a negative ratio = %d, want the raw 1000", got)
	}
	if got := scaleTrafficBytes(0, 4); got != 0 {
		t.Fatalf("scaled zero = %d, want 0", got)
	}
}
