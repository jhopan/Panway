package model

import (
	"path/filepath"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupWalletTopUpDB(t *testing.T) {
	t.Helper()
	dsn := "file:" + filepath.ToSlash(filepath.Join(t.TempDir(), "wallet.db")) + "?_busy_timeout=5000"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("gagal membuka db uji: %v", err)
	}
	previous := DB
	DB = db
	t.Cleanup(func() { DB = previous })
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := DB.AutoMigrate(&WalletTopUp{}); err != nil {
		t.Fatalf("auto migrate gagal: %v", err)
	}
}

func TestRecordWalletTopUpIsIdempotent(t *testing.T) {
	setupWalletTopUpDB(t)

	inserted, err := RecordWalletTopUp("inv-1", "PUBLIC1", 1, 25000, 25000)
	if err != nil || !inserted {
		t.Fatalf("insert pertama harus berhasil: inserted=%v err=%v", inserted, err)
	}
	inserted, err = RecordWalletTopUp("inv-1", "PUBLIC1", 1, 25000, 25000)
	if err != nil || inserted {
		t.Fatalf("invoice yang sama harus ditolak: inserted=%v err=%v", inserted, err)
	}
	inserted, err = RecordWalletTopUp("inv-2", "PUBLIC1", 1, 10000, 10000)
	if err != nil || !inserted {
		t.Fatalf("invoice lain harus berhasil: inserted=%v err=%v", inserted, err)
	}

	var count int64
	DB.Model(&WalletTopUp{}).Count(&count)
	if count != 2 {
		t.Fatalf("harus ada 2 baris, dapat %d", count)
	}
}

func TestRecordWalletTopUpRequiresInvoice(t *testing.T) {
	setupWalletTopUpDB(t)
	if _, err := RecordWalletTopUp("", "PUBLIC1", 1, 100, 100); err == nil {
		t.Fatal("invoice kosong harus ditolak")
	}
}
