package database

import (
	"encoding/json"
	"testing"

	"github.com/alireza0/s-ui/cmd/migration"
	"github.com/alireza0/s-ui/config"
	"github.com/alireza0/s-ui/database/model"
)

// Fork: the upgrade path a node takes, `sui migrate` and then the service's
// InitDB, from a database a four-part fork release (1.6.6.1) left behind. Its
// inbounds table predates the enable column (1.6.7). The inbounds must come
// out enabled with their data intact, the version row must move to the
// running version, and nothing may be rebuilt.
func TestUpgradeFromFork1661(t *testing.T) {
	t.Setenv("SUI_DB_FOLDER", t.TempDir())
	path := config.GetDBPath()

	if err := InitDB(path); err != nil {
		t.Fatal(err)
	}
	// Back to the 1.6.6 schema and a 1.6.6.1 version row.
	if err := db.Exec("ALTER TABLE inbounds DROP COLUMN enable").Error; err != nil {
		t.Fatal(err)
	}
	// JSON columns are BLOBs, as gorm writes json.RawMessage.
	if err := db.Exec("INSERT INTO inbounds (type, tag, options) VALUES ('vless', 'kept', ?)", []byte(`{"listen_port":443}`)).Error; err != nil {
		t.Fatal(err)
	}
	client := model.Client{Name: "someone", Enable: true, Config: json.RawMessage(`{"vless":{"name":"someone"}}`),
		Inbounds: json.RawMessage(`[1]`), Links: json.RawMessage(`[]`)}
	if err := db.Create(&client).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("DELETE FROM settings WHERE key = 'version'").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Setting{Key: "version", Value: "1.6.6.1"}).Error; err != nil {
		t.Fatal(err)
	}
	closeTestDB(t)

	if err := migration.MigrateDb(); err != nil {
		t.Fatal(err)
	}
	if err := InitDB(path); err != nil {
		t.Fatal(err)
	}
	defer closeTestDB(t)

	var inbounds []model.Inbound
	if err := db.Find(&inbounds).Error; err != nil {
		t.Fatal(err)
	}
	if len(inbounds) != 1 || inbounds[0].Tag != "kept" {
		t.Fatalf("inbounds = %+v, want only 'kept'", inbounds)
	}
	if !inbounds[0].Enable {
		t.Error("the inbound came out disabled")
	}
	if string(inbounds[0].Options) != `{"listen_port":443}` {
		t.Errorf("options = %s", inbounds[0].Options)
	}
	var clients int64
	if err := db.Model(&model.Client{}).Count(&clients).Error; err != nil {
		t.Fatal(err)
	}
	if clients != 1 {
		t.Errorf("clients = %d, want 1", clients)
	}
	var versions []string
	if err := db.Model(&model.Setting{}).Where("key = ?", "version").Pluck("value", &versions).Error; err != nil {
		t.Fatal(err)
	}
	if len(versions) != 1 || versions[0] != config.GetVersion() {
		t.Errorf("version rows = %v, want [%s]", versions, config.GetVersion())
	}
}

func closeTestDB(t *testing.T) {
	t.Helper()
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
}
