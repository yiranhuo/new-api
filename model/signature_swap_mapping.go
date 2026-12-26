package model

import (
	"errors"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SignatureSwapMapping stores one S2 -> S1 signature pair created by the
// channel signature-swap feature. SwappedHash is the SHA-256 hex digest of the
// replacement signature handed to the client; OriginalSignature is the
// signature the upstream returned and expects to see again on the next turn.
type SignatureSwapMapping struct {
	Id                int64  `json:"id" gorm:"primaryKey"`
	SwappedHash       string `json:"swapped_hash" gorm:"type:varchar(64);uniqueIndex"`
	OriginalSignature string `json:"original_signature" gorm:"type:text"`
	ChannelId         int    `json:"channel_id" gorm:"index"`
	Model             string `json:"model" gorm:"type:varchar(255)"`
	CreatedAt         int64  `json:"created_at"`
	ExpiresAt         int64  `json:"expires_at" gorm:"index"`
}

func (SignatureSwapMapping) TableName() string {
	return "signature_swap_mappings"
}

// SaveSignatureSwapMapping upserts the S2 -> S1 mapping for a swapped
// signature. A replacement signature minted once is normally used by exactly
// one request; upsert keeps a reused signature pointing at the latest original
// rather than failing the request.
func SaveSignatureSwapMapping(swappedHash string, originalSignature string, channelId int, model string, expiresAt int64) error {
	swappedHash = strings.TrimSpace(swappedHash)
	originalSignature = strings.TrimSpace(originalSignature)
	if swappedHash == "" || originalSignature == "" {
		return errors.New("signature_swap: empty mapping key or original signature")
	}
	if DB == nil {
		return nil
	}
	now := time.Now().Unix()
	record := SignatureSwapMapping{
		SwappedHash:       swappedHash,
		OriginalSignature: originalSignature,
		ChannelId:         channelId,
		Model:             model,
		CreatedAt:         now,
		ExpiresAt:         expiresAt,
	}
	return DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "swapped_hash"}},
		DoUpdates: clause.AssignmentColumns([]string{"original_signature", "channel_id", "model", "created_at", "expires_at"}),
	}).Create(&record).Error
}

// GetSignatureSwapMapping returns the original signature for a swapped
// signature, or an empty string when missing or expired.
func GetSignatureSwapMapping(swappedHash string) string {
	swappedHash = strings.TrimSpace(swappedHash)
	if swappedHash == "" || DB == nil {
		return ""
	}
	var record SignatureSwapMapping
	err := DB.Where("swapped_hash = ?", swappedHash).First(&record).Error
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			common.SysError(common.LogText("failed to load signature swap mapping: %s", err.Error()))
		}
		return ""
	}
	if record.ExpiresAt > 0 && record.ExpiresAt < time.Now().Unix() {
		return ""
	}
	return record.OriginalSignature
}

// DeleteExpiredSignatureSwapMappings removes mappings whose retention elapsed.
func DeleteExpiredSignatureSwapMappings() {
	if DB == nil {
		return
	}
	if err := DB.Where("expires_at > 0 AND expires_at < ?", time.Now().Unix()).Delete(&SignatureSwapMapping{}).Error; err != nil {
		common.SysError(common.LogText("failed to delete expired signature swap mappings: %s", err.Error()))
	}
}
