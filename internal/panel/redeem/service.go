package redeem

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/features"
	"github.com/mycloud/mycloud/internal/shared/security"
)

const (
	KindQuotaBonusGB   = "quota_bonus_gb"
	KindPlanUpgrade    = "plan_upgrade"
	bytesPerGiB        = int64(1024 * 1024 * 1024)
	minDriveQuotaBytes = int64(1024 * 1024) // 到期扣回時硬碟最低保底配額 1 MiB，避免負數配額異常
)

// CreateRequest 定義管理員建立兌換碼的參數。
type CreateRequest struct {
	Code          string `json:"code"`
	Kind          string `json:"kind"` // quota_bonus_gb | plan_upgrade
	BonusGB       int64  `json:"bonus_gb"`
	PlanID        string `json:"plan_id"`
	MaxUses       int    `json:"max_uses"`
	ExpiresInDays int    `json:"expires_in_days"` // 領取截止天數（0 = 永不過期）
	BenefitDays   int    `json:"benefit_days"`    // 兌換後權益有效天數（0 = 永久生效）
	Note          string `json:"note"`
}

// TemporaryQuotaGrant 描述單筆目前仍生效中的暫時空間加成。
type TemporaryQuotaGrant struct {
	RecordID         string    `json:"record_id"`
	Code             string    `json:"code"`
	BonusGB          int64     `json:"bonus_gb"`
	RedeemedAt       time.Time `json:"redeemed_at"`
	BenefitExpiresAt time.Time `json:"benefit_expires_at"`
}

// DriveQuotaBreakdown 拆解單顆硬碟的永久配額、永久兌換加成與暫時加成空間。
type DriveQuotaBreakdown struct {
	DriveID             string                `json:"drive_id"`
	DriveName           string                `json:"drive_name"`
	NodeName            string                `json:"node_name,omitempty"`
	TotalQuotaBytes     int64                 `json:"total_quota_bytes"`
	UsedTotalBytes      int64                 `json:"used_total_bytes"`
	IsOverQuota         bool                  `json:"is_over_quota"`
	BaseQuotaBytes      int64                 `json:"base_quota_bytes"`
	PermanentQuotaBytes int64                 `json:"permanent_quota_bytes"`
	PermanentBonusGB    int64                 `json:"permanent_bonus_gb"`
	TemporaryBonusGB    int64                 `json:"temporary_bonus_gb"`
	TemporaryGrants     []TemporaryQuotaGrant `json:"temporary_grants"`
}

// PlanOverview 呈現使用者目前的生效方案與基礎永久方案狀態。
type PlanOverview struct {
	CurrentPlan            *domain.Plan         `json:"current_plan"`
	PermanentPlan          *domain.Plan         `json:"permanent_plan"`
	IsTemporary            bool                 `json:"is_temporary"`
	ActiveTemporaryUpgrade *domain.RedeemRecord `json:"active_temporary_upgrade,omitempty"`
}

// UserSummary 彙整使用者的空間額度明細、方案狀態與歷史兌換紀錄。
type UserSummary struct {
	Drives  []DriveQuotaBreakdown `json:"drives"`
	Plan    PlanOverview          `json:"plan"`
	Records []domain.RedeemRecord `json:"records"`
}

// Service 管理既有使用者的空間加成與方案升級兌換碼。
type Service struct {
	store   domain.FullStore
	featMgr *features.Manager
}

// NewService 建立兌換碼服務。
func NewService(store domain.FullStore, featMgr *features.Manager) *Service {
	return &Service{store: store, featMgr: featMgr}
}

// Create 建立新的兌換碼。
func (s *Service) Create(ctx context.Context, adminUsername string, req CreateRequest) (*domain.RedeemCode, error) {
	kind := strings.TrimSpace(req.Kind)
	if kind != KindQuotaBonusGB && kind != KindPlanUpgrade {
		return nil, errors.New("兌換碼類型僅支援 quota_bonus_gb 或 plan_upgrade")
	}
	if kind == KindQuotaBonusGB && req.BonusGB <= 0 {
		return nil, errors.New("空間加成兌換碼必須指定大於 0 的 GB 數值")
	}
	if kind == KindPlanUpgrade {
		if strings.TrimSpace(req.PlanID) == "" {
			return nil, errors.New("方案升級兌換碼必須指定目標方案")
		}
		if _, err := s.store.GetPlanByID(ctx, req.PlanID); err != nil {
			return nil, errors.New("指定的目標方案不存在")
		}
	}
	if req.BenefitDays < 0 {
		return nil, errors.New("權益有效天數不可為負數（0 代表永久生效）")
	}

	code := strings.ToUpper(strings.TrimSpace(req.Code))
	if code == "" {
		raw, err := security.GenerateRandomHex(6)
		if err != nil {
			return nil, err
		}
		code = "RDM-" + strings.ToUpper(raw)
	}
	if len(code) < 4 || len(code) > 48 {
		return nil, errors.New("兌換碼長度需介於 4 至 48 字元")
	}
	maxUses := req.MaxUses
	if maxUses < 0 {
		maxUses = 1
	}
	var exp *time.Time
	if req.ExpiresInDays > 0 {
		t := time.Now().UTC().Add(time.Duration(req.ExpiresInDays) * 24 * time.Hour)
		exp = &t
	}

	rc := &domain.RedeemCode{
		ID:          uuid.NewString(),
		Code:        code,
		Kind:        kind,
		BonusGB:     req.BonusGB,
		PlanID:      strings.TrimSpace(req.PlanID),
		MaxUses:     maxUses,
		BenefitDays: req.BenefitDays,
		Note:        strings.TrimSpace(req.Note),
		CreatedBy:   adminUsername,
		ExpiresAt:   exp,
		CreatedAt:   time.Now().UTC(),
	}
	if err := s.store.CreateRedeemCode(ctx, rc); err != nil {
		return nil, err
	}
	return rc, nil
}

// Redeem 向後相容的兌換介面，未指定硬碟時自動套用至第一顆個人硬碟。
func (s *Service) Redeem(ctx context.Context, user *domain.User, rawCode string) (string, error) {
	return s.RedeemWithOptions(ctx, user, rawCode, "")
}

// RedeemWithOptions 使用者兌換序號並套用至指定個人硬碟或帳號方案。
// 設計上先預檢目標硬碟與方案合法性，再原子消耗序號次數，避免參數錯誤白白扣次。
func (s *Service) RedeemWithOptions(ctx context.Context, user *domain.User, rawCode, targetDriveID string) (string, error) {
	if !s.featMgr.Get(ctx).Redeem.Enabled {
		return "", errors.New("管理員目前已停用兌換碼功能")
	}
	code := strings.ToUpper(strings.TrimSpace(rawCode))
	if code == "" {
		return "", errors.New("請輸入兌換碼")
	}

	now := time.Now().UTC()
	// 先處理該系統已到期的限時權益，避免套用前狀態過期
	_, _ = s.RevertExpiredBenefits(ctx, now)

	// 預檢兌換碼與目標資源（尚未消耗次數）
	preview, err := s.store.GetRedeemCodeByCode(ctx, code)
	if err != nil {
		return "", errors.New("找不到此兌換碼")
	}

	var targetDrive *domain.Drive
	var targetPlan *domain.Plan
	var prevPlanID string
	var prevStorageLimitGB int64

	switch preview.Kind {
	case KindQuotaBonusGB:
		targetDrive, err = s.resolveTargetDrive(ctx, user.ID, targetDriveID)
		if err != nil {
			return "", err
		}
	case KindPlanUpgrade:
		targetPlan, err = s.store.GetPlanByID(ctx, preview.PlanID)
		if err != nil {
			return "", errors.New("目標方案不存在")
		}
		// 若使用者目前處於限時方案升級中，沿用最原始的永久基礎方案，確保到期後能正確還原
		prevPlanID, prevStorageLimitGB = s.resolveBaselinePlan(ctx, user)
	default:
		return "", errors.New("不支援的兌換碼類型")
	}

	rc, recordID, err := s.store.ConsumeRedeemCode(ctx, code, user.ID, now)
	if err != nil {
		return "", err
	}

	var benefitExp *time.Time
	durationLabel := "永久生效"
	if rc.BenefitDays > 0 {
		t := now.Add(time.Duration(rc.BenefitDays) * 24 * time.Hour)
		benefitExp = &t
		durationLabel = fmt.Sprintf("限時 %d 天（至 %s）", rc.BenefitDays, t.Format("2006-01-02 15:04 UTC"))
	}

	rec := &domain.RedeemRecord{
		ID:               recordID,
		RedeemCodeID:     rc.ID,
		Code:             rc.Code,
		UserID:           user.ID,
		Kind:             rc.Kind,
		BonusGB:          rc.BonusGB,
		BenefitDays:      rc.BenefitDays,
		BenefitExpiresAt: benefitExp,
		RedeemedAt:       now,
	}

	switch rc.Kind {
	case KindQuotaBonusGB:
		newQuota := targetDrive.QuotaBytes + rc.BonusGB*bytesPerGiB
		if err := s.store.UpdateDriveQuota(ctx, targetDrive.ID, targetDrive.Name, newQuota); err != nil {
			return "", fmt.Errorf("更新硬碟空間額度失敗: %w", err)
		}
		msg := fmt.Sprintf("兌換成功！已為硬碟「%s」增加 %d GB 空間（%s）", targetDrive.Name, rc.BonusGB, durationLabel)
		rec.TargetDriveID = targetDrive.ID
		rec.TargetDriveName = targetDrive.Name
		rec.Detail = msg
		_ = s.store.UpdateRedeemRecordDetails(ctx, rec)
		return msg, nil

	case KindPlanUpgrade:
		latestUser, err := s.store.GetUserByID(ctx, user.ID)
		if err != nil {
			latestUser = user
		}
		u := *latestUser
		u.PlanID = targetPlan.ID
		u.StorageLimitGB = targetPlan.StorageLimitGB
		if err := s.store.UpdateUserFull(ctx, &u); err != nil {
			return "", fmt.Errorf("升級方案失敗: %w", err)
		}
		msg := fmt.Sprintf("兌換成功！您的帳號已升級為「%s」方案（%s）", targetPlan.Name, durationLabel)
		rec.PlanID = targetPlan.ID
		rec.PlanName = targetPlan.Name
		rec.PreviousPlanID = prevPlanID
		rec.PreviousStorageLimitGB = prevStorageLimitGB
		rec.Detail = msg
		_ = s.store.UpdateRedeemRecordDetails(ctx, rec)
		return msg, nil

	default:
		return "", errors.New("不支援的兌換碼類型")
	}
}

// RevertExpiredBenefits 掃描並收回所有已到期且尚未收回的限時空間加成與限時方案升級。
// 若硬碟收回後出現「已用 > 新配額」，系統保留所有既有檔案並由上傳配額檢查自動限制新增寫入。
func (s *Service) RevertExpiredBenefits(ctx context.Context, now time.Time) (int, error) {
	expired, err := s.store.ListExpiredUnrevertedRedeemRecords(ctx, now)
	if err != nil {
		return 0, err
	}
	reverted := 0
	for _, rec := range expired {
		switch rec.Kind {
		case KindQuotaBonusGB:
			if rec.TargetDriveID != "" && rec.BonusGB > 0 {
				if drv, err := s.store.GetDriveByID(ctx, rec.TargetDriveID); err == nil && drv != nil {
					newQuota := drv.QuotaBytes - rec.BonusGB*bytesPerGiB
					if newQuota < minDriveQuotaBytes {
						newQuota = minDriveQuotaBytes
					}
					if err := s.store.UpdateDriveQuota(ctx, drv.ID, drv.Name, newQuota); err != nil {
						continue
					}
				}
			}
			if err := s.store.MarkRedeemRecordReverted(ctx, rec.ID, now); err == nil {
				reverted++
				_ = s.store.CreateAuditLog(ctx, &domain.AuditLog{
					ID:         uuid.NewString(),
					UserID:     rec.UserID,
					Username:   rec.Username,
					Action:     "system.redeem_benefit_expired",
					TargetType: "redeem_record",
					TargetID:   rec.ID,
					Detail:     fmt.Sprintf("限時空間加成 %d GB（代碼 %s，硬碟 %s）已到期自動收回", rec.BonusGB, rec.Code, rec.TargetDriveName),
					CreatedAt:  now,
				})
			}

		case KindPlanUpgrade:
			if err := s.revertExpiredPlanUpgrade(ctx, rec, now); err != nil {
				continue
			}
			if err := s.store.MarkRedeemRecordReverted(ctx, rec.ID, now); err == nil {
				reverted++
				_ = s.store.CreateAuditLog(ctx, &domain.AuditLog{
					ID:         uuid.NewString(),
					UserID:     rec.UserID,
					Username:   rec.Username,
					Action:     "system.redeem_benefit_expired",
					TargetType: "redeem_record",
					TargetID:   rec.ID,
					Detail:     fmt.Sprintf("限時方案升級「%s」（代碼 %s）已到期自動收回", rec.PlanName, rec.Code),
					CreatedAt:  now,
				})
			}
		default:
			if err := s.store.MarkRedeemRecordReverted(ctx, rec.ID, now); err == nil {
				reverted++
			}
		}
	}
	return reverted, nil
}

// GetUserSummary 彙整指定使用者的空間額度拆解（永久 vs 暫時）、方案狀態與完整兌換明細。
func (s *Service) GetUserSummary(ctx context.Context, user *domain.User) (*UserSummary, error) {
	now := time.Now().UTC()
	_, _ = s.RevertExpiredBenefits(ctx, now)

	latestUser, err := s.store.GetUserByID(ctx, user.ID)
	if err != nil {
		latestUser = user
	}

	drives, err := s.store.ListDrivesByUser(ctx, latestUser.ID)
	if err != nil {
		return nil, err
	}
	records, err := s.store.ListRedeemRecordsByUser(ctx, latestUser.ID)
	if err != nil {
		return nil, err
	}

	// 建立每顆硬碟的永久兌換加成與生效中暫時加成索引
	permBonusByDrive := make(map[string]int64)
	tempBonusByDrive := make(map[string]int64)
	tempGrantsByDrive := make(map[string][]TemporaryQuotaGrant)

	var activeTempPlan *domain.RedeemRecord
	for i := range records {
		rec := records[i]
		if rec.Kind == KindQuotaBonusGB && rec.TargetDriveID != "" {
			if rec.BenefitExpiresAt == nil {
				permBonusByDrive[rec.TargetDriveID] += rec.BonusGB
			} else if rec.RevertedAt == nil && rec.BenefitExpiresAt.After(now) {
				tempBonusByDrive[rec.TargetDriveID] += rec.BonusGB
				tempGrantsByDrive[rec.TargetDriveID] = append(tempGrantsByDrive[rec.TargetDriveID], TemporaryQuotaGrant{
					RecordID:         rec.ID,
					Code:             rec.Code,
					BonusGB:          rec.BonusGB,
					RedeemedAt:       rec.RedeemedAt,
					BenefitExpiresAt: *rec.BenefitExpiresAt,
				})
			}
		}
		if rec.Kind == KindPlanUpgrade && rec.BenefitExpiresAt != nil && rec.RevertedAt == nil && rec.BenefitExpiresAt.After(now) {
			if activeTempPlan == nil && rec.PlanID == latestUser.PlanID {
				cp := rec
				activeTempPlan = &cp
			}
		}
	}

	driveBreakdowns := make([]DriveQuotaBreakdown, 0, len(drives))
	for _, d := range drives {
		if d.OwnerUserID != latestUser.ID {
			continue
		}
		usedTotal := d.UsedBytes + d.ReservedBytes + d.TrashBytes + d.VersionBytes
		tempGB := tempBonusByDrive[d.ID]
		permGB := permBonusByDrive[d.ID]
		permQuota := d.QuotaBytes - tempGB*bytesPerGiB
		if permQuota < 0 {
			permQuota = 0
		}
		baseQuota := permQuota - permGB*bytesPerGiB
		if baseQuota < 0 {
			baseQuota = 0
		}
		grants := tempGrantsByDrive[d.ID]
		if grants == nil {
			grants = []TemporaryQuotaGrant{}
		}
		driveBreakdowns = append(driveBreakdowns, DriveQuotaBreakdown{
			DriveID:             d.ID,
			DriveName:           d.Name,
			NodeName:            d.NodeName,
			TotalQuotaBytes:     d.QuotaBytes,
			UsedTotalBytes:      usedTotal,
			IsOverQuota:         usedTotal > d.QuotaBytes,
			BaseQuotaBytes:      baseQuota,
			PermanentQuotaBytes: permQuota,
			PermanentBonusGB:    permGB,
			TemporaryBonusGB:    tempGB,
			TemporaryGrants:     grants,
		})
	}

	currentPlan, _ := s.store.GetPlanByID(ctx, latestUser.PlanID)
	permanentPlan := currentPlan
	if activeTempPlan != nil && activeTempPlan.PreviousPlanID != "" {
		if p, err := s.store.GetPlanByID(ctx, activeTempPlan.PreviousPlanID); err == nil && p != nil {
			permanentPlan = p
		}
	}

	return &UserSummary{
		Drives: driveBreakdowns,
		Plan: PlanOverview{
			CurrentPlan:            currentPlan,
			PermanentPlan:          permanentPlan,
			IsTemporary:            activeTempPlan != nil,
			ActiveTemporaryUpgrade: activeTempPlan,
		},
		Records: records,
	}, nil
}

func (s *Service) resolveTargetDrive(ctx context.Context, userID, targetDriveID string) (*domain.Drive, error) {
	drives, err := s.store.ListDrivesByUser(ctx, userID)
	if err != nil {
		return nil, errors.New("讀取個人硬碟失敗")
	}
	owned := make([]domain.Drive, 0, len(drives))
	for _, d := range drives {
		if d.OwnerUserID == userID {
			owned = append(owned, d)
		}
	}
	if len(owned) == 0 {
		return nil, errors.New("找不到可套用空間加成的個人硬碟")
	}

	wanted := strings.TrimSpace(targetDriveID)
	if wanted == "" {
		d := owned[0]
		return &d, nil
	}
	for _, d := range owned {
		if d.ID == wanted {
			cp := d
			return &cp, nil
		}
	}
	return nil, errors.New("指定的目標硬碟不存在或不屬於目前帳號")
}

func (s *Service) resolveBaselinePlan(ctx context.Context, user *domain.User) (string, int64) {
	now := time.Now().UTC()
	records, err := s.store.ListRedeemRecordsByUser(ctx, user.ID)
	if err == nil {
		for _, rec := range records {
			if rec.Kind == KindPlanUpgrade && rec.BenefitExpiresAt != nil && rec.RevertedAt == nil && rec.BenefitExpiresAt.After(now) && rec.PreviousPlanID != "" {
				return rec.PreviousPlanID, rec.PreviousStorageLimitGB
			}
		}
	}
	latestUser, err := s.store.GetUserByID(ctx, user.ID)
	if err == nil && latestUser != nil {
		return latestUser.PlanID, latestUser.StorageLimitGB
	}
	return user.PlanID, user.StorageLimitGB
}

func (s *Service) revertExpiredPlanUpgrade(ctx context.Context, expiredRec domain.RedeemRecord, now time.Time) error {
	u, err := s.store.GetUserByID(ctx, expiredRec.UserID)
	if err != nil || u == nil {
		return nil
	}
	// 若使用者已由管理員手動或永久升級改為其他方案，不再覆寫
	if u.PlanID != expiredRec.PlanID {
		return nil
	}

	// 檢查該使用者是否仍有其他尚未到期的限時方案升級
	records, err := s.store.ListRedeemRecordsByUser(ctx, expiredRec.UserID)
	if err == nil {
		for _, r := range records {
			if r.ID == expiredRec.ID {
				continue
			}
			if r.Kind == KindPlanUpgrade && r.BenefitExpiresAt != nil && r.RevertedAt == nil && r.BenefitExpiresAt.After(now) {
				if p, pErr := s.store.GetPlanByID(ctx, r.PlanID); pErr == nil && p != nil {
					updated := *u
					updated.PlanID = p.ID
					updated.StorageLimitGB = p.StorageLimitGB
					return s.store.UpdateUserFull(ctx, &updated)
				}
			}
		}
	}

	if expiredRec.PreviousPlanID == "" {
		return nil
	}
	updated := *u
	updated.PlanID = expiredRec.PreviousPlanID
	updated.StorageLimitGB = expiredRec.PreviousStorageLimitGB
	if prevPlan, pErr := s.store.GetPlanByID(ctx, expiredRec.PreviousPlanID); pErr == nil && prevPlan != nil {
		updated.StorageLimitGB = prevPlan.StorageLimitGB
	}
	return s.store.UpdateUserFull(ctx, &updated)
}
