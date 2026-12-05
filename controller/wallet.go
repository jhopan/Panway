package controller

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jhopan/Panway/common/config"
	"github.com/jhopan/Panway/common/ctxkey"
	"github.com/jhopan/Panway/common/logger"
	"github.com/jhopan/Panway/common/walletclient"
	"github.com/jhopan/Panway/model"
)

// walletClient lazily builds the PanWallet client from config. It returns nil
// when PanWallet integration is disabled, so every caller must handle that.
func walletClient() *walletclient.Client {
	if !config.PanWalletEnabled || config.PanWalletURL == "" {
		return nil
	}
	return walletclient.New(config.PanWalletURL, config.PanWalletKey)
}

// LinkWalletRequest is the payload for linking a PanWallet wallet.
//
// public_id links an existing wallet by its short id. provider+external_id
// resolves a channel identity (telegram, whatsapp, email) through PanWallet,
// which also returns the internal wallet id needed for holds.
type LinkWalletRequest struct {
	PublicID    string `json:"public_id"`
	Provider    string `json:"provider"`
	ExternalID  string `json:"external_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
}

// LinkWallet links the logged-in user to a PanWallet wallet.
//
// The customer enters their short PanWallet id. Panway verifies it against the
// PanWallet API before storing, so a typo cannot silently link the wrong
// wallet.
func LinkWallet(c *gin.Context) {
	client := walletClient()
	if client == nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Integrasi PanWallet belum diaktifkan",
		})
		return
	}

	var req LinkWalletRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}

	var publicID, walletUserID string
	var balance walletclient.Balance

	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	externalID := strings.TrimSpace(req.ExternalID)
	if provider != "" && externalID != "" {
		identity, err := client.ResolveIdentity(provider, externalID, req.Username, req.DisplayName)
		if err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "Identitas belum ditautkan ke wallet: " + err.Error(),
			})
			return
		}
		if identity.Status != "" && identity.Status != "active" {
			c.JSON(http.StatusOK, gin.H{"success": false, "message": "Wallet diblokir"})
			return
		}
		publicID = identity.PublicID
		walletUserID = identity.WalletUserID
		balance = walletclient.Balance{
			PublicID:  identity.PublicID,
			Balance:   identity.Balance,
			Held:      identity.Held,
			Available: identity.Available,
			Currency:  identity.Currency,
			Status:    identity.Status,
		}
	} else {
		publicID = strings.ToUpper(strings.TrimSpace(req.PublicID))
		if publicID == "" {
			c.JSON(http.StatusOK, gin.H{"success": false, "message": "ID wallet wajib diisi"})
			return
		}
		bal, err := client.GetBalance(publicID)
		if err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "Wallet tidak ditemukan: " + err.Error(),
			})
			return
		}
		if bal.Status != "" && bal.Status != "active" {
			c.JSON(http.StatusOK, gin.H{"success": false, "message": "Wallet diblokir"})
			return
		}
		if bal.PublicID != "" {
			publicID = bal.PublicID
		}
		balance = bal
	}

	userId := c.GetInt(ctxkey.Id)
	if existing, err := model.GetWalletLinkByUserId(userId); err == nil && existing.PublicID != publicID {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Akun ini sudah tertaut ke wallet lain. Hubungi admin untuk melepas tautan.",
		})
		return
	}

	if err := model.UpsertWalletLink(userId, publicID, walletUserID); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"public_id":      publicID,
			"wallet_user_id": walletUserID,
			"balance":        balance.Balance,
			"available":      balance.Available,
			"currency":       balance.Currency,
		},
	})
}

// UnlinkWallet removes the wallet link of the logged-in user.
func UnlinkWallet(c *gin.Context) {
	if err := model.DeleteWalletLink(c.GetInt(ctxkey.Id)); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": ""})
}

// GetWallet returns the linked wallet and its live balance.
func GetWallet(c *gin.Context) {
	link, err := model.GetWalletLinkByUserId(c.GetInt(ctxkey.Id))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Wallet belum ditautkan",
		})
		return
	}
	data := gin.H{
		"public_id":      link.PublicID,
		"wallet_user_id": link.WalletUserID,
	}
	if wc := walletClient(); wc != nil {
		var bal walletclient.Balance
		var err error
		if link.WalletUserID != "" {
			bal, err = wc.GetWallet(link.WalletUserID)
			if err != nil {
				logger.SysError("panwallet product balance failed, using public balance: " + err.Error())
				bal, err = wc.GetBalance(link.PublicID)
			}
		} else {
			bal, err = wc.GetBalance(link.PublicID)
		}
		if err == nil {
			data["balance"] = bal.Balance
			data["available"] = bal.Available
			data["held"] = bal.Held
			data["currency"] = bal.Currency
			data["status"] = bal.Status
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": data})
}

// WalletWebhook receives PanWallet's notification after a paid top-up and
// credits the matching Panway user once per invoice.
//
// PanWallet owns the payment; Panway only mirrors the amount into quota.
// Idempotency comes from the invoice id, so a retried webhook is ignored
// instead of crediting twice.
func WalletWebhook(c *gin.Context) {
	if config.PanWalletWebhookSecret != "" {
		provided := c.Query("secret")
		if provided == "" {
			provided = c.GetHeader("X-Panwallet-Secret")
		}
		if subtle.ConstantTimeCompare([]byte(provided), []byte(config.PanWalletWebhookSecret)) != 1 {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid webhook secret"})
			return
		}
	}

	var body struct {
		Event     string `json:"event"`
		PublicID  string `json:"public_id"`
		Amount    int64  `json:"amount"`
		Balance   int64  `json:"balance"`
		PaidAt    int64  `json:"paid_at"`
		InvoiceID string `json:"invoice_id"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}
	if body.Event != "topup.paid" {
		c.JSON(http.StatusOK, gin.H{"ok": true, "ignored": body.Event})
		return
	}
	if body.Amount <= 0 || strings.TrimSpace(body.InvoiceID) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "amount and invoice_id are required"})
		return
	}

	publicID := strings.ToUpper(strings.TrimSpace(body.PublicID))
	link, err := model.GetWalletLinkByPublicId(publicID)
	if err != nil {
		logger.SysError("panwallet webhook: no Panway user linked to " + publicID)
		c.JSON(http.StatusOK, gin.H{"ok": true, "ignored": "wallet not linked"})
		return
	}

	quota := int64(float64(body.Amount) * config.PanWalletQuotaPerIDR)
	if quota <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "amount converts to zero quota"})
		return
	}
	credited, err := model.RecordWalletTopUp(body.InvoiceID, publicID, link.UserId, body.Amount, quota)
	if err != nil {
		logger.SysError("panwallet webhook: " + err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{"error": "cannot record top-up"})
		return
	}
	if !credited {
		c.JSON(http.StatusOK, gin.H{"ok": true, "duplicate": true})
		return
	}
	if err := model.IncreaseUserQuota(link.UserId, quota); err != nil {
		if deleteErr := model.DeleteWalletTopUp(body.InvoiceID); deleteErr != nil {
			logger.SysError("panwallet webhook: cannot roll back top-up: " + deleteErr.Error())
		}
		logger.SysError("panwallet webhook: cannot credit quota: " + err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{"error": "cannot credit quota"})
		return
	}
	if err := model.CacheUpdateUserQuota(c.Request.Context(), link.UserId); err != nil {
		logger.SysError("panwallet webhook: cache refresh failed: " + err.Error())
	}
	model.RecordTopupLog(c.Request.Context(), link.UserId,
		fmt.Sprintf("Top up PanWallet %s Rp%d", body.InvoiceID, body.Amount), int(quota))

	c.JSON(http.StatusOK, gin.H{"ok": true, "quota": quota})
}

// AdminTopUpWallet credits a user's quota from a PanWallet wallet on the
// admin's behalf. Used when the customer paid but the self-service sync did
// not run (for example an offline QRIS invoice).
func AdminTopUpWallet(c *gin.Context) {
	if walletClient() == nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Integrasi PanWallet belum diaktifkan",
		})
		return
	}

	var req struct {
		UserId    int    `json:"user_id"`
		PublicID  string `json:"public_id"`
		AmountIDR int64  `json:"amount_idr"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	if req.AmountIDR <= 0 {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "amount_idr harus positif"})
		return
	}

	link, err := model.GetWalletLinkByUserId(req.UserId)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "User belum punya wallet tertaut"})
		return
	}
	publicID := req.PublicID
	if publicID == "" {
		publicID = link.PublicID
	}

	bal, err := walletClient().GetBalance(publicID)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	if bal.Available < req.AmountIDR {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": fmt.Sprintf("Saldo wallet tidak cukup. Tersedia Rp%d", bal.Available),
		})
		return
	}

	quota := int64(float64(req.AmountIDR) * config.PanWalletQuotaPerIDR)
	if err := model.IncreaseUserQuota(req.UserId, quota); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	model.RecordTopupLog(c.Request.Context(), req.UserId,
		fmt.Sprintf("Top up via PanWallet (admin) Rp%d", req.AmountIDR), int(quota))

	auditf(c, "wallet admin topup user=%d amount=%d", req.UserId, req.AmountIDR)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    gin.H{"quota": quota, "amount_idr": req.AmountIDR},
	})
}

// ListWalletLinks returns every wallet link, for the admin overview.
func ListWalletLinks(c *gin.Context) {
	links, err := model.ListWalletLinks()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": links})
}

var _ = errors.Is
var _ = strconv.Itoa
