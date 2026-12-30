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
	KindQuotaBonusGB = "quota_bonus_gb"
	KindPlanUpgrade  = "plan_upgrade"
	bytesPerGiB      = int64(1024 * 1024 * 1024)
)

// CreateRequest 定義管理員建立兌換碼的參數。
type CreateRequest struct {
	Code          string `json:"code"`
	Kind          string `json:"kind"` // quota_bonus_gb | plan_upgrade
	BonusGB       int64  `json:"bonus_gb"`
	PlanID        string `json:"plan_id"`
	MaxUses       int    `json:"max_uses"`
	ExpiresInDays int    `json:"expires_in_days"`
	Note          string `json:"note"`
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
		ID:        uuid.NewString(),
		Code:      code,
		Kind:      kind,
		BonusGB:   req.BonusGB,
		PlanID:    strings.TrimSpace(req.PlanID),
		MaxUses:   maxUses,
		Note:      strings.TrimSpace(req.Note),
		CreatedBy: adminUsername,
		ExpiresAt: exp,
		CreatedAt: time.Now().UTC(),
	}
	if err := s.store.CreateRedeemCode(ctx, rc); err != nil {
		return nil, err
	}
	return rc, nil
}

// Redeem 使用者兌換序號並套用對應空間加成或方案升級。
func (s *Service) Redeem(ctx context.Context, user *domain.User, rawCode string) (string, error) {
	if !s.featMgr.Get(ctx).Redeem.Enabled {
		return "", errors.New("管理員目前已停用兌換碼功能")
	}
	code := strings.ToUpper(strings.TrimSpace(rawCode))
	if code == "" {
		return "", errors.New("請輸入兌換碼")
	}

	rc, err := s.store.ConsumeRedeemCode(ctx, code, user.ID, time.Now().UTC())
	if err != nil {
		return "", err
	}

	switch rc.Kind {
	case KindQuotaBonusGB:
		drives, err := s.store.ListDrivesByUser(ctx, user.ID)
		if err != nil || len(drives) == 0 {
			return "", errors.New("找不到可套用空間加成的個人硬碟")
		}
		target := drives[0]
		newQuota := target.QuotaBytes + rc.BonusGB*bytesPerGiB
		if err := s.store.UpdateDriveQuota(ctx, target.ID, target.Name, newQuota); err != nil {
			return "", fmt.Errorf("更新硬碟空間額度失敗: %w", err)
		}
		return fmt.Sprintf("兌換成功！已為硬碟「%s」增加 %d GB 空間", target.Name, rc.BonusGB), nil

	case KindPlanUpgrade:
		plan, err := s.store.GetPlanByID(ctx, rc.PlanID)
		if err != nil {
			return "", errors.New("目標方案不存在")
		}
		u := *user
		u.PlanID = plan.ID
		u.StorageLimitGB = plan.StorageLimitGB
		if err := s.store.UpdateUserFull(ctx, &u); err != nil {
			return "", fmt.Errorf("升級方案失敗: %w", err)
		}
		return fmt.Sprintf("兌換成功！您的帳號已升級為「%s」方案", plan.Name), nil
	default:
		return "", errors.New("不支援的兌換碼類型")
	}
}
