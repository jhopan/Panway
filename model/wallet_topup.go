package model

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
)

// WalletTopUp records a PanWallet payment that Panway already credited, keyed
// by the PanWallet invoice id. PanWallet may retry its webhook, and without
// this table a retry would credit the customer twice.
type WalletTopUp struct {
	Id        int    `json:"id"`
	InvoiceID string `json:"invoice_id" gorm:"type:char(64);uniqueIndex"`
	PublicID  string `json:"public_id" gorm:"type:char(32);index"`
	UserId    int    `json:"user_id" gorm:"index"`
	AmountIDR int64  `json:"amount_idr" gorm:"column:amount_idr"`
	Quota     int64  `json:"quota"`
	CreatedAt int64  `json:"created_at" gorm:"bigint"`
}

func DeleteWalletTopUp(invoiceID string) error {
	return DB.Where("invoice_id = ?", invoiceID).Delete(&WalletTopUp{}).Error
}

// RecordWalletTopUp stores the payment. It reports false when the invoice was
// already credited, which is the normal answer to a webhook retry.
func RecordWalletTopUp(invoiceID, publicID string, userId int, amountIDR, quota int64) (bool, error) {
	if invoiceID == "" {
		return false, errors.New("invoice id is empty")
	}
	row := WalletTopUp{
		InvoiceID: invoiceID,
		PublicID:  publicID,
		UserId:    userId,
		AmountIDR: amountIDR,
		Quota:     quota,
		CreatedAt: time.Now().Unix(),
	}
	result := DB.Create(&row)
	if result.Error == nil {
		return true, nil
	}
	if errors.Is(result.Error, gorm.ErrDuplicatedKey) {
		return false, nil
	}
	// SQLite and MySQL report the unique index violation as a constraint
	// error instead of ErrDuplicatedKey.
	message := result.Error.Error()
	if strings.Contains(message, "UNIQUE constraint failed") || strings.Contains(message, "duplicate key") {
		return false, nil
	}
	return false, result.Error
}
