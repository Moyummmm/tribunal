# 项目完整代码 (按开发顺序)

---

## Phase 1: 最小可用 (MVP)

### 1. 项目脚手架

#### go.mod
```go
module awesomeProject02

go 1.23.0

require (
	github.com/gin-gonic/gin v1.9.1
	github.com/shopspring/decimal v1.3.1
	go.uber.org/zap v1.26.0
	gorm.io/driver/postgres v1.5.4
	gorm.io/gorm v1.25.5
	github.com/spf13/viper v1.17.0
	github.com/go-playground/validator/v10 v10.15.5
)
```

#### configs/config.yaml
```yaml
server:
  port: 8080
  mode: debug  # debug/release

database:
  driver: postgres
  host: localhost
  port: 5432
  user: court_user
  password: court_pass
  dbname: court_db
  sslmode: disable

log:
  level: debug
  format: json
```

#### internal/infra/config/config.go
```go
package config

import (
	"github.com/spf13/viper"
)

type Config struct {
	Server   ServerConfig   `mapstructure:"server"`
	Database DatabaseConfig `mapstructure:"database"`
	Log      LogConfig      `mapstructure:"log"`
}

type ServerConfig struct {
	Port int    `mapstructure:"port"`
	Mode string `mapstructure:"mode"`
}

type DatabaseConfig struct {
	Driver   string `mapstructure:"driver"`
	Host     string `mapstructure:"host"`
	Port     int    `mapstructure:"port"`
	User     string `mapstructure:"user"`
	Password string `mapstructure:"password"`
	DBName   string `mapstructure:"dbname"`
	SSLMode  string `mapstructure:"sslmode"`
}

type LogConfig struct {
	Level  string `mapstructure:"level"`
	Format string `mapstructure:"format"`
}

var C *Config

func Load(path string) error {
	viper.SetConfigFile(path)
	viper.AutomaticEnv()

	if err := viper.ReadInConfig(); err != nil {
		return err
	}

	C = &Config{}
	return viper.Unmarshal(C)
}
```

#### internal/infra/logger/logger.go
```go
package logger

import (
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

var L *zap.Logger

func Init(level, format string) error {
	cfg := zap.NewProductionConfig()

	switch level {
	case "debug":
		cfg.Level = zap.NewAtomicLevelAt(zap.DebugLevel)
	case "info":
		cfg.Level = zap.NewAtomicLevelAt(zap.InfoLevel)
	case "warn":
		cfg.Level = zap.NewAtomicLevelAt(zap.WarnLevel)
	}

	if format == "console" {
		cfg.Encoding = "console"
		cfg.EncoderConfig.EncodeTime = zapcore.ISO8601TimeEncoder
	}

	var err error
	L, err = cfg.Build()
	return err
}

func Sync() {
	if L != nil {
		L.Sync()
	}
}
```

#### internal/infra/database/db.go
```go
package database

import (
	"awesomeProject02/internal/infra/config"
	"fmt"

	"go.uber.org/zap"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var DB *gorm.DB

func Init(cfg *config.DatabaseConfig, log *zap.Logger) error {
	var err error
	var dialector gorm.Dialector

	switch cfg.Driver {
	case "postgres":
		dsn := fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
			cfg.Host, cfg.Port, cfg.User, cfg.Password, cfg.DBName, cfg.SSLMode)
		dialector = postgres.Open(dsn)
	default:
		return fmt.Errorf("unsupported driver: %s", cfg.Driver)
	}

	gormLogger := logger.New(
		log.Sugar(),
		logger.Config{
			LogLevel:                  logger.Info,
			IgnoreRecordNotFoundError: true,
		},
	)

	DB, err = gorm.Open(dialector, &gorm.Config{
		Logger: gormLogger,
	})
	return err
}

func AutoMigrate(models ...interface{}) error {
	return DB.AutoMigrate(models...)
}
```

---

### 2. 领域层 (Domain)

#### internal/domain/state.go
```go
package domain

// ProposalStatus 提案状态
type ProposalStatus string

const (
	StatusDraft            ProposalStatus = "DRAFT"
	StatusPendingReview    ProposalStatus = "PENDING_REVIEW"
	StatusNegotiating      ProposalStatus = "NEGOTIATING"
	StatusConsensusReached ProposalStatus = "CONSENSUS_REACHED"
	StatusAwaitingFulfill  ProposalStatus = "AWAITING_FULFILLMENT"
	StatusAwaitingSettle   ProposalStatus = "AWAITING_SETTLEMENT"
	StatusSettled          ProposalStatus = "SETTLED"
	StatusRejected         ProposalStatus = "REJECTED"
	StatusCancelled        ProposalStatus = "CANCELLED"
)

// Event 触发事件
type Event string

const (
	EventSubmit        Event = "SUBMIT"
	EventApprove       Event = "APPROVE"
	EventCounter       Event = "COUNTER"
	EventAcceptCounter Event = "ACCEPT_COUNTER"
	EventExecute       Event = "EXECUTE"
	EventUploadProof   Event = "UPLOAD_PROOF"
	EventMarkPaid      Event = "MARK_PAID"
	EventReject        Event = "REJECT"
	EventCancel        Event = "CANCEL"
	EventTimeout       Event = "TIMEOUT"
)

// VoteStatus 投票状态
type VoteStatus string

const (
	VotePending   VoteStatus = "PENDING"
	VoteApproved  VoteStatus = "APPROVED"
	VoteCountered VoteStatus = "COUNTERED"
	VoteRejected  VoteStatus = "REJECTED"
)

// PaymentStatus 支付状态
type PaymentStatus string

const (
	PaymentUnpaid PaymentStatus = "UNPAID"
	PaymentPaid   PaymentStatus = "PAID"
)

// SplitStrategy 分摊策略
type SplitStrategy string

const (
	SplitEqual      SplitStrategy = "EQUAL"
	SplitPercentage SplitStrategy = "PERCENTAGE"
	SplitFixed      SplitStrategy = "FIXED"
)
```

#### internal/domain/proposal.go
```go
package domain

import (
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// Proposal 提案实体
type Proposal struct {
	ID            uint64          `gorm:"primaryKey" json:"id"`
	GroupID       uint64          `gorm:"not null;index" json:"group_id"`
	InitiatorID   uint64          `gorm:"not null" json:"initiator_id"`
	Title         string          `gorm:"size:255;not null" json:"title"`
	Description   string          `gorm:"type:text" json:"description"`
	TotalAmount   decimal.Decimal `gorm:"type:decimal(15,2);not null" json:"total_amount"`
	Status        ProposalStatus  `gorm:"size:32;not null;default:'DRAFT'" json:"status"`
	SplitStrategy SplitStrategy   `gorm:"size:32;default:'EQUAL'" json:"split_strategy"`
	Version       int             `gorm:"not null;default:0" json:"version"` // 乐观锁
	ExpiresAt     *time.Time      `json:"expires_at"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`

	Participants []Participant `gorm:"foreignKey:ProposalID" json:"participants,omitempty"`
}

// TableName 指定表名
func (Proposal) TableName() string {
	return "proposals"
}

// BeforeCreate 创建前钩子
func (p *Proposal) BeforeCreate(tx *gorm.DB) error {
	if p.Status == "" {
		p.Status = StatusDraft
	}
	if p.SplitStrategy == "" {
		p.SplitStrategy = SplitEqual
	}
	return nil
}

// IsParticipant 检查用户是否是参与人
func (p *Proposal) IsParticipant(userID uint64) bool {
	for _, pp := range p.Participants {
		if pp.UserID == userID {
			return true
		}
	}
	return false
}

// AllApproved 检查是否所有人都已同意
func (p *Proposal) AllApproved() bool {
	for _, pp := range p.Participants {
		if pp.UserID == p.InitiatorID {
			continue // 发起人不需要自己同意
		}
		if pp.VoteStatus != VoteApproved {
			return false
		}
	}
	return len(p.Participants) > 1
}

// GetParticipant 获取指定参与人
func (p *Proposal) GetParticipant(userID uint64) *Participant {
	for i := range p.Participants {
		if p.Participants[i].UserID == userID {
			return &p.Participants[i]
		}
	}
	return nil
}
```

#### internal/domain/participant.go
```go
package domain

import (
	"github.com/shopspring/decimal"
)

// Participant 提案参与人
type Participant struct {
	ID             uint64          `gorm:"primaryKey" json:"id"`
	ProposalID     uint64          `gorm:"not null;index" json:"proposal_id"`
	UserID         uint64          `gorm:"not null" json:"user_id"`
	ExpectedAmount decimal.Decimal `gorm:"type:decimal(15,2);not null" json:"expected_amount"`
	PaidAmount     decimal.Decimal `gorm:"type:decimal(15,2);default:0" json:"paid_amount"`
	VoteStatus     VoteStatus      `gorm:"size:32;default:'PENDING'" json:"vote_status"`
	PaymentStatus  PaymentStatus   `gorm:"size:32;default:'UNPAID'" json:"payment_status"`
	CounterAmount  *decimal.Decimal `gorm:"type:decimal(15,2)" json:"counter_amount,omitempty"`
	CounterComment string          `gorm:"type:text" json:"counter_comment,omitempty"`
}

// TableName 指定表名
func (Participant) TableName() string {
	return "proposal_participants"
}
```

#### internal/domain/state_log.go
```go
package domain

import (
	"time"
)

// StateLog 状态流转审计日志 (Append-Only!)
type StateLog struct {
	ID         uint64         `gorm:"primaryKey" json:"id"`
	ProposalID uint64         `gorm:"not null;index" json:"proposal_id"`
	OperatorID uint64         `gorm:"not null" json:"operator_id"`
	OldStatus  ProposalStatus `gorm:"size:32;not null" json:"old_status"`
	NewStatus  ProposalStatus `gorm:"size:32;not null" json:"new_status"`
	Event      Event          `gorm:"size:32;not null" json:"event"`
	Comment    string         `gorm:"type:text" json:"comment"`
	CreatedAt  time.Time      `json:"created_at"`
}

// TableName 指定表名
func (StateLog) TableName() string {
	return "proposal_state_logs"
}
```

#### internal/domain/errors.go
```go
package domain

import "errors"

var (
	ErrConcurrentModification = errors.New("提案已被他人更新，请刷新重试")
	ErrInvalidTransition      = errors.New("当前状态不允许此操作")
	ErrPermissionDenied       = errors.New("权限不足")
	ErrProposalNotFound       = errors.New("提案不存在")
	ErrInvalidAmount          = errors.New("金额不合法")
	ErrInvalidSplit           = errors.New("分摊方案不合法")
	ErrAlreadyVoted           = errors.New("已投票，不能重复操作")
)
```

---

### 3. 数据访问层 (Repository)

#### internal/repository/proposal_repo.go
```go
package repository

import (
	"awesomeProject02/internal/domain"
	"context"
	"errors"

	"gorm.io/gorm"
)

// ProposalRepository 提案仓库接口
type ProposalRepository interface {
	Create(ctx context.Context, proposal *domain.Proposal) error
	FindByID(ctx context.Context, id uint64) (*domain.Proposal, error)
	FindByIDWithParticipants(ctx context.Context, id uint64) (*domain.Proposal, error)
	FindByGroupID(ctx context.Context, groupID uint64, offset, limit int) ([]domain.Proposal, int64, error)
	Update(ctx context.Context, proposal *domain.Proposal) error
	UpdateWithVersion(ctx context.Context, proposal *domain.Proposal) error
	Transaction(ctx context.Context, fn func(*gorm.DB) error) error
}

// proposalRepo 实现
type proposalRepo struct {
	db *gorm.DB
}

func NewProposalRepository(db *gorm.DB) ProposalRepository {
	return &proposalRepo{db: db}
}

func (r *proposalRepo) Create(ctx context.Context, proposal *domain.Proposal) error {
	return r.db.WithContext(ctx).Create(proposal).Error
}

func (r *proposalRepo) FindByID(ctx context.Context, id uint64) (*domain.Proposal, error) {
	var p domain.Proposal
	err := r.db.WithContext(ctx).First(&p, id).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrProposalNotFound
		}
		return nil, err
	}
	return &p, nil
}

func (r *proposalRepo) FindByIDWithParticipants(ctx context.Context, id uint64) (*domain.Proposal, error) {
	var p domain.Proposal
	err := r.db.WithContext(ctx).Preload("Participants").First(&p, id).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrProposalNotFound
		}
		return nil, err
	}
	return &p, nil
}

func (r *proposalRepo) FindByGroupID(ctx context.Context, groupID uint64, offset, limit int) ([]domain.Proposal, int64, error) {
	var proposals []domain.Proposal
	var total int64

	db := r.db.WithContext(ctx).Model(&domain.Proposal{}).Where("group_id = ?", groupID)
	db.Count(&total)
	err := db.Order("created_at DESC").Offset(offset).Limit(limit).Find(&proposals).Error
	return proposals, total, err
}

func (r *proposalRepo) Update(ctx context.Context, proposal *domain.Proposal) error {
	return r.db.WithContext(ctx).Save(proposal).Error
}

// UpdateWithVersion 乐观锁更新
func (r *proposalRepo) UpdateWithVersion(ctx context.Context, proposal *domain.Proposal) error {
	result := r.db.WithContext(ctx).Model(&domain.Proposal{}).
		Where("id = ? AND version = ?", proposal.ID, proposal.Version-1).
		Updates(map[string]interface{}{
			"status":     proposal.Status,
			"version":    proposal.Version,
			"updated_at": proposal.UpdatedAt,
		})

	if result.RowsAffected == 0 {
		return domain.ErrConcurrentModification
	}
	return result.Error
}

func (r *proposalRepo) Transaction(ctx context.Context, fn func(*gorm.DB) error) error {
	return r.db.WithContext(ctx).Transaction(fn)
}
```

#### internal/repository/state_log_repo.go
```go
package repository

import (
	"awesomeProject02/internal/domain"
	"context"

	"gorm.io/gorm"
)

// StateLogRepository 状态日志仓库接口
type StateLogRepository interface {
	Create(ctx context.Context, log *domain.StateLog) error
	FindByProposalID(ctx context.Context, proposalID uint64) ([]domain.StateLog, error)
}

type stateLogRepo struct {
	db *gorm.DB
}

func NewStateLogRepository(db *gorm.DB) StateLogRepository {
	return &stateLogRepo{db: db}
}

func (r *stateLogRepo) Create(ctx context.Context, log *domain.StateLog) error {
	return r.db.WithContext(ctx).Create(log).Error
}

func (r *stateLogRepo) FindByProposalID(ctx context.Context, proposalID uint64) ([]domain.StateLog, error) {
	var logs []domain.StateLog
	err := r.db.WithContext(ctx).
		Where("proposal_id = ?", proposalID).
		Order("created_at ASC").
		Find(&logs).Error
	return logs, err
}
```

---

### 4. 业务逻辑层 (Service)

#### internal/service/split_calculator.go
```go
package service

import (
	"awesomeProject02/internal/domain"
	"errors"

	"github.com/shopspring/decimal"
)

// SplitInput 分摊输入
type SplitInput struct {
	UserID      uint64
	Percentage  *decimal.Decimal // 百分比 (0-100)
	FixedAmount *decimal.Decimal // 固定金额
}

// SplitResult 分摊结果
type SplitResult struct {
	UserID uint64
	Amount decimal.Decimal
}

// SplitCalculator 分摊计算器
type SplitCalculator struct{}

func NewSplitCalculator() *SplitCalculator {
	return &SplitCalculator{}
}

// Calculate 执行分摊计算
func (c *SplitCalculator) Calculate(
	total decimal.Decimal,
	strategy domain.SplitStrategy,
	inputs []SplitInput,
) ([]SplitResult, error) {
	switch strategy {
	case domain.SplitEqual:
		return c.calculateEqual(total, inputs)
	case domain.SplitPercentage:
		return c.calculatePercentage(total, inputs)
	case domain.SplitFixed:
		return c.calculateFixed(total, inputs)
	default:
		return nil, errors.New("未知的分摊策略")
	}
}

// calculateEqual 均摊
func (c *SplitCalculator) calculateEqual(
	total decimal.Decimal,
	inputs []SplitInput,
) ([]SplitResult, error) {
	n := len(inputs)
	if n == 0 {
		return nil, errors.New("参与人不能为空")
	}

	base := total.Div(decimal.NewFromInt(int64(n)))
	results := make([]SplitResult, n)

	for i, in := range inputs {
		results[i] = SplitResult{
			UserID: in.UserID,
			Amount: base,
		}
	}

	// 处理除不尽的情况：最后一抹多拿
	sum := base.Mul(decimal.NewFromInt(int64(n)))
	diff := total.Sub(sum)
	if !diff.IsZero() {
		results[n-1].Amount = results[n-1].Amount.Add(diff)
	}

	return results, nil
}

// calculatePercentage 按比例
func (c *SplitCalculator) calculatePercentage(
	total decimal.Decimal,
	inputs []SplitInput,
) ([]SplitResult, error) {
	if len(inputs) == 0 {
		return nil, errors.New("参与人不能为空")
	}

	results := make([]SplitResult, len(inputs))
	totalPercent := decimal.Zero

	for i, in := range inputs {
		if in.Percentage == nil {
			return nil, errors.New("百分比策略需要指定每个人的比例")
		}
		totalPercent = totalPercent.Add(*in.Percentage)
		results[i] = SplitResult{
			UserID: in.UserID,
			Amount: total.Mul(*in.Percentage).Div(decimal.NewFromInt(100)),
		}
	}

	// 验证总比例是否为100%
	if !totalPercent.Equal(decimal.NewFromInt(100)) {
		return nil, errors.New("总比例必须等于100%")
	}

	return results, nil
}

// calculateFixed 固定金额 + 剩余均摊
func (c *SplitCalculator) calculateFixed(
	total decimal.Decimal,
	inputs []SplitInput,
) ([]SplitResult, error) {
	fixedSum := decimal.Zero
	var fixedUsers, remainingUsers []SplitInput

	for _, in := range inputs {
		if in.FixedAmount != nil && in.FixedAmount.GreaterThan(decimal.Zero) {
			fixedSum = fixedSum.Add(*in.FixedAmount)
			fixedUsers = append(fixedUsers, in)
		} else {
			remainingUsers = append(remainingUsers, in)
		}
	}

	if fixedSum.GreaterThan(total) {
		return nil, errors.New("固定金额总和超过总金额")
	}

	results := []SplitResult{}

	// 固定金额用户
	for _, in := range fixedUsers {
		results = append(results, SplitResult{
			UserID: in.UserID,
			Amount: *in.FixedAmount,
		})
	}

	// 剩余均摊
	if len(remainingUsers) > 0 {
		remaining := total.Sub(fixedSum)
		remainingResults, err := c.calculateEqual(remaining, remainingUsers)
		if err != nil {
			return nil, err
		}
		results = append(results, remainingResults...)
	}

	return results, nil
}
```

#### internal/service/state_machine.go
```go
package service

import (
	"awesomeProject02/internal/domain"
	"awesomeProject02/internal/repository"
	"context"
	"errors"
	"fmt"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// Transition 状态流转定义
type Transition struct {
	From       domain.ProposalStatus
	Event      domain.Event
	To         domain.ProposalStatus
	Guard      func(p *domain.Proposal, actor uint64, payload map[string]interface{}) error
	SideEffect func(p *domain.Proposal, payload map[string]interface{}) error
}

// StateMachine 状态机
type StateMachine struct {
	proposalRepo  repository.ProposalRepository
	stateLogRepo  repository.StateLogRepository
	calculator    *SplitCalculator
	transitions   []Transition
}

func NewStateMachine(
	proposalRepo repository.ProposalRepository,
	stateLogRepo repository.StateLogRepository,
) *StateMachine {
	sm := &StateMachine{
		proposalRepo: proposalRepo,
		stateLogRepo: stateLogRepo,
		calculator:   NewSplitCalculator(),
	}
	sm.initTransitions()
	return sm
}

// initTransitions 初始化状态流转表
func (sm *StateMachine) initTransitions() {
	sm.transitions = []Transition{
		// DRAFT -> PENDING_REVIEW (提交)
		{
			From:  domain.StatusDraft,
			Event: domain.EventSubmit,
			To:    domain.StatusPendingReview,
			Guard: func(p *domain.Proposal, actor uint64, payload map[string]interface{}) error {
				if len(p.Participants) < 1 {
					return errors.New("至少需要一个参与人")
				}
				return nil
			},
		},

		// PENDING_REVIEW -> CONSENSUS_REACHED (同意)
		{
			From:  domain.StatusPendingReview,
			Event: domain.EventApprove,
			To:    domain.StatusConsensusReached,
			Guard: func(p *domain.Proposal, actor uint64, payload map[string]interface{}) error {
				if actor == p.InitiatorID {
					return errors.New("发起人无需自己同意")
				}
				if !p.IsParticipant(actor) {
					return errors.New("只有参与人可以投票")
				}
				participant := p.GetParticipant(actor)
				if participant.VoteStatus == domain.VoteApproved {
					return errors.New("已经同意过了")
				}
				if participant.VoteStatus == domain.VoteCountered {
					return errors.New("已发起反提案，不能同意")
				}
				return nil
			},
			SideEffect: func(p *domain.Proposal, payload map[string]interface{}) error {
				// 更新参与人投票状态
				return nil
			},
		},

		// PENDING_REVIEW -> NEGOTIATING (反提案)
		{
			From:  domain.StatusPendingReview,
			Event: domain.EventCounter,
			To:    domain.StatusNegotiating,
			Guard: func(p *domain.Proposal, actor uint64, payload map[string]interface{}) error {
				if actor == p.InitiatorID {
					return errors.New("发起人不能发起反提案")
				}
				if !p.IsParticipant(actor) {
					return errors.New("只有参与人可以发起反提案")
				}
				// 验证新金额
				newAmount, ok := payload["new_amount"].(decimal.Decimal)
				if !ok || newAmount.LessThanOrEqual(decimal.Zero) {
					return errors.New("反提案金额必须大于0")
				}
				return nil
			},
			SideEffect: func(p *domain.Proposal, payload map[string]interface{}) error {
				// 更新参与人的反提案信息
				return nil
			},
		},

		// NEGOTIATING -> CONSENSUS_REACHED (接受反提案)
		{
			From:  domain.StatusNegotiating,
			Event: domain.EventAcceptCounter,
			To:    domain.StatusConsensusReached,
			Guard: func(p *domain.Proposal, actor uint64, payload map[string]interface{}) error {
				if actor != p.InitiatorID {
					return errors.New("只有发起人可接受反提案")
				}
				return nil
			},
		},

		// CONSENSUS_REACHED -> AWAITING_FULFILLMENT (去执行)
		{
			From:  domain.StatusConsensusReached,
			Event: domain.EventExecute,
			To:    domain.StatusAwaitingFulfill,
			Guard: func(p *domain.Proposal, actor uint64, payload map[string]interface{}) error {
				if actor != p.InitiatorID {
					return errors.New("只有发起人可执行")
				}
				return nil
			},
		},

		// AWAITING_FULFILLMENT -> AWAITING_SETTLEMENT (上传凭证)
		{
			From:  domain.StatusAwaitingFulfill,
			Event: domain.EventUploadProof,
			To:    domain.StatusAwaitingSettle,
			Guard: func(p *domain.Proposal, actor uint64, payload map[string]interface{}) error {
				if actor != p.InitiatorID {
					return errors.New("只有发起人可上传凭证")
				}
				return nil
			},
		},

		// AWAITING_SETTLEMENT -> SETTLED (标记已支付)
		{
			From:  domain.StatusAwaitingSettle,
			Event: domain.EventMarkPaid,
			To:    domain.StatusSettled,
			Guard: func(p *domain.Proposal, actor uint64, payload map[string]interface{}) error {
				if actor != p.InitiatorID {
					return errors.New("只有发起人可确认收款")
				}
				// 检查是否所有人都已支付
				for _, pp := range p.Participants {
					if pp.UserID == p.InitiatorID {
						continue
					}
					if pp.PaymentStatus != domain.PaymentPaid {
						return errors.New("还有人未支付")
					}
				}
				return nil
			},
		},

		// 通用：发起人可取消
		{
			From:  domain.StatusDraft,
			Event: domain.EventCancel,
			To:    domain.StatusCancelled,
			Guard: sm.onlyInitiatorGuard(),
		},
		{
			From:  domain.StatusPendingReview,
			Event: domain.EventCancel,
			To:    domain.StatusCancelled,
			Guard: sm.onlyInitiatorGuard(),
		},
	}
}

func (sm *StateMachine) onlyInitiatorGuard() func(*domain.Proposal, uint64, map[string]interface{}) error {
	return func(p *domain.Proposal, actor uint64, payload map[string]interface{}) error {
		if actor != p.InitiatorID {
			return errors.New("只有发起人可以操作")
		}
		return nil
	}
}

// findTransition 查找合法流转
func (sm *StateMachine) findTransition(
	from domain.ProposalStatus,
	event domain.Event,
) *Transition {
	for _, t := range sm.transitions {
		if t.From == from && t.Event == event {
			return &t
		}
	}
	return nil
}

// Trigger 触发状态流转
func (sm *StateMachine) Trigger(
	ctx context.Context,
	proposalID uint64,
	event domain.Event,
	actorID uint64,
	payload map[string]interface{},
) error {
	return sm.proposalRepo.Transaction(ctx, func(tx *gorm.DB) error {
		// 使用事务内的 repo
		proposalRepo := repository.NewProposalRepository(tx)
		stateLogRepo := repository.NewStateLogRepository(tx)

		// 1. 获取提案 (带参与人)
		p, err := proposalRepo.FindByIDWithParticipants(ctx, proposalID)
		if err != nil {
			return err
		}

		// 2. 查找合法流转
		trans := sm.findTransition(p.Status, event)
		if trans == nil {
			return fmt.Errorf("%w: 从 %s 状态不能执行 %s 操作", domain.ErrInvalidTransition, p.Status, event)
		}

		// 3. 执行 Guard 检查
		if trans.Guard != nil {
			if err := trans.Guard(p, actorID, payload); err != nil {
				return err
			}
		}

		oldStatus := p.Status

		// 4. 执行副作用 (在更新状态前)
		if trans.SideEffect != nil {
			if err := trans.SideEffect(p, payload); err != nil {
				return err
			}
		}

		// 5. 更新状态 (乐观锁)
		p.Status = trans.To
		p.Version++

		if err := proposalRepo.UpdateWithVersion(ctx, p); err != nil {
			return err
		}

		// 6. 记录审计日志
		comment := ""
		if c, ok := payload["comment"].(string); ok {
			comment = c
		}
		log := &domain.StateLog{
			ProposalID: proposalID,
			OperatorID: actorID,
			OldStatus:  oldStatus,
			NewStatus:  trans.To,
			Event:      event,
			Comment:    comment,
		}
		if err := stateLogRepo.Create(ctx, log); err != nil {
			return err
		}

		return nil
	})
}

// CanTrigger 检查是否可以触发事件 (不执行)
func (sm *StateMachine) CanTrigger(
	p *domain.Proposal,
	event domain.Event,
	actorID uint64,
) bool {
	trans := sm.findTransition(p.Status, event)
	if trans == nil {
		return false
	}
	if trans.Guard != nil {
		if err := trans.Guard(p, actorID, nil); err != nil {
			return false
		}
	}
	return true
}
```

#### internal/service/proposal_service.go
```go
package service

import (
	"awesomeProject02/internal/domain"
	"awesomeProject02/internal/repository"
	"context"
	"errors"
	"time"

	"github.com/shopspring/decimal"
)

// CreateProposalRequest 创建提案请求
type CreateProposalRequest struct {
	GroupID       uint64                 `json:"group_id" binding:"required"`
	InitiatorID   uint64                 `json:"initiator_id" binding:"required"`
	Title         string                 `json:"title" binding:"required,max=255"`
	Description   string                 `json:"description"`
	TotalAmount   decimal.Decimal        `json:"total_amount" binding:"required"`
	SplitStrategy domain.SplitStrategy   `json:"split_strategy"`
	Participants  []ParticipantInput     `json:"participants" binding:"required,min=1"`
	ExpiresAt     *time.Time             `json:"expires_at"`
}

type ParticipantInput struct {
	UserID uint64 `json:"user_id" binding:"required"`
}

// ApproveRequest 同意请求
type ApproveRequest struct {
	UserID  uint64 `json:"user_id" binding:"required"`
	Comment string `json:"comment"`
}

// CounterRequest 反提案请求
type CounterRequest struct {
	UserID         uint64           `json:"user_id" binding:"required"`
	NewAmount      decimal.Decimal  `json:"new_amount" binding:"required"`
	NewSplit       []SplitDetail    `json:"new_split"`
	CounterComment string           `json:"counter_comment"`
}

type SplitDetail struct {
	UserID uint64          `json:"user_id" binding:"required"`
	Amount decimal.Decimal `json:"amount" binding:"required"`
}

// ProposalService 提案服务
type ProposalService struct {
	proposalRepo repository.ProposalRepository
	stateLogRepo repository.StateLogRepository
	stateMachine *StateMachine
	calculator   *SplitCalculator
}

func NewProposalService(
	proposalRepo repository.ProposalRepository,
	stateLogRepo repository.StateLogRepository,
) *ProposalService {
	return &ProposalService{
		proposalRepo: proposalRepo,
		stateLogRepo: stateLogRepo,
		stateMachine: NewStateMachine(proposalRepo, stateLogRepo),
		calculator:   NewSplitCalculator(),
	}
}

// Create 创建提案
func (s *ProposalService) Create(ctx context.Context, req CreateProposalRequest) (*domain.Proposal, error) {
	// 计算分摊
	inputs := make([]SplitInput, len(req.Participants))
	for i, p := range req.Participants {
		inputs[i] = SplitInput{UserID: p.UserID}
	}

	splitResults, err := s.calculator.Calculate(req.TotalAmount, req.SplitStrategy, inputs)
	if err != nil {
		return nil, err
	}

	// 构建参与人
	participants := make([]domain.Participant, len(splitResults))
	for i, r := range splitResults {
		participants[i] = domain.Participant{
			UserID:         r.UserID,
			ExpectedAmount: r.Amount,
			VoteStatus:     domain.VotePending,
			PaymentStatus:  domain.PaymentUnpaid,
		}
	}

	// 检查发起人是否在参与人中
	hasInitiator := false
	for _, p := range participants {
		if p.UserID == req.InitiatorID {
			hasInitiator = true
			break
		}
	}
	if !hasInitiator {
		return nil, errors.New("发起人必须是参与人之一")
	}

	proposal := &domain.Proposal{
		GroupID:       req.GroupID,
		InitiatorID:   req.InitiatorID,
		Title:         req.Title,
		Description:   req.Description,
		TotalAmount:   req.TotalAmount,
		Status:        domain.StatusDraft,
		SplitStrategy: req.SplitStrategy,
		ExpiresAt:     req.ExpiresAt,
		Participants:  participants,
	}

	if err := s.proposalRepo.Create(ctx, proposal); err != nil {
		return nil, err
	}

	return proposal, nil
}

// GetByID 获取提案详情
func (s *ProposalService) GetByID(ctx context.Context, id uint64) (*domain.Proposal, error) {
	return s.proposalRepo.FindByIDWithParticipants(ctx, id)
}

// GetByGroupID 获取群组提案列表
func (s *ProposalService) GetByGroupID(ctx context.Context, groupID uint64, page, size int) ([]domain.Proposal, int64, error) {
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 20
	}
	offset := (page - 1) * size
	return s.proposalRepo.FindByGroupID(ctx, groupID, offset, size)
}

// Submit 提交提案 (DRAFT -> PENDING_REVIEW)
func (s *ProposalService) Submit(ctx context.Context, proposalID, actorID uint64, comment string) error {
	return s.stateMachine.Trigger(ctx, proposalID, domain.EventSubmit, actorID, map[string]interface{}{
		"comment": comment,
	})
}

// Approve 同意提案
func (s *ProposalService) Approve(ctx context.Context, proposalID uint64, req ApproveRequest) error {
	return s.stateMachine.Trigger(ctx, proposalID, domain.EventApprove, req.UserID, map[string]interface{}{
		"comment": req.Comment,
	})
}

// Counter 发起反提案
func (s *ProposalService) Counter(ctx context.Context, proposalID uint64, req CounterRequest) error {
	return s.stateMachine.Trigger(ctx, proposalID, domain.EventCounter, req.UserID, map[string]interface{}{
		"new_amount":      req.NewAmount,
		"new_split":       req.NewSplit,
		"counter_comment": req.CounterComment,
	})
}

// AcceptCounter 接受反提案
func (s *ProposalService) AcceptCounter(ctx context.Context, proposalID, actorID uint64, comment string) error {
	return s.stateMachine.Trigger(ctx, proposalID, domain.EventAcceptCounter, actorID, map[string]interface{}{
		"comment": comment,
	})
}

// Execute 开始执行
func (s *ProposalService) Execute(ctx context.Context, proposalID, actorID uint64, comment string) error {
	return s.stateMachine.Trigger(ctx, proposalID, domain.EventExecute, actorID, map[string]interface{}{
		"comment": comment,
	})
}

// UploadProof 上传凭证
func (s *ProposalService) UploadProof(ctx context.Context, proposalID, actorID uint64, proofURL, comment string) error {
	return s.stateMachine.Trigger(ctx, proposalID, domain.EventUploadProof, actorID, map[string]interface{}{
		"proof_url": proofURL,
		"comment":   comment,
	})
}

// MarkParticipantPaid 标记参与人已支付
func (s *ProposalService) MarkParticipantPaid(ctx context.Context, proposalID, participantID, actorID uint64) error {
	return s.proposalRepo.Transaction(ctx, func(tx *gorm.DB) error {
		proposalRepo := repository.NewProposalRepository(tx)

		p, err := proposalRepo.FindByIDWithParticipants(ctx, proposalID)
		if err != nil {
			return err
		}

		if p.InitiatorID != actorID {
			return domain.ErrPermissionDenied
		}

		participant := p.GetParticipant(participantID)
		if participant == nil {
			return errors.New("参与人不存在")
		}

		participant.PaymentStatus = domain.PaymentPaid
		participant.PaidAmount = participant.ExpectedAmount

		// 更新参与人
		if err := tx.Model(&domain.Participant{}).
			Where("id = ?", participant.ID).
			Updates(map[string]interface{}{
				"payment_status": domain.PaymentPaid,
				"paid_amount":    participant.ExpectedAmount,
			}).Error; err != nil {
			return err
		}

		return nil
	})
}

// MarkPaid 标记全部支付完成
func (s *ProposalService) MarkPaid(ctx context.Context, proposalID, actorID uint64, comment string) error {
	return s.stateMachine.Trigger(ctx, proposalID, domain.EventMarkPaid, actorID, map[string]interface{}{
		"comment": comment,
	})
}

// Cancel 取消提案
func (s *ProposalService) Cancel(ctx context.Context, proposalID, actorID uint64, comment string) error {
	return s.stateMachine.Trigger(ctx, proposalID, domain.EventCancel, actorID, map[string]interface{}{
		"comment": comment,
	})
}

// GetHistory 获取提案历史
func (s *ProposalService) GetHistory(ctx context.Context, proposalID uint64) ([]domain.StateLog, error) {
	return s.stateLogRepo.FindByProposalID(ctx, proposalID)
}
```

---

### 5. API 层

#### internal/api/handler/proposal_handler.go
```go
package handler

import (
	"awesomeProject02/internal/domain"
	"awesomeProject02/internal/service"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

// ProposalHandler 提案处理器
type ProposalHandler struct {
	proposalService *service.ProposalService
}

func NewProposalHandler(proposalService *service.ProposalService) *ProposalHandler {
	return &ProposalHandler{proposalService: proposalService}
}

// Response 统一响应
type Response struct {
	Code    int         `json:"code"`
	Data    interface{} `json:"data"`
	Message string      `json:"message"`
}

func success(data interface{}) Response {
	return Response{Code: 200, Data: data, Message: "success"}
}

func fail(code int, message string) Response {
	return Response{Code: code, Data: nil, Message: message}
}

// Create 创建提案
func (h *ProposalHandler) Create(c *gin.Context) {
	var req service.CreateProposalRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, fail(4001, err.Error()))
		return
	}

	proposal, err := h.proposalService.Create(c.Request.Context(), req)
	if err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusCreated, success(proposal))
}

// Get 获取提案详情
func (h *ProposalHandler) Get(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, fail(4001, "无效ID"))
		return
	}

	proposal, err := h.proposalService.GetByID(c.Request.Context(), id)
	if err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, success(proposal))
}

// ListByGroup 获取群组提案列表
func (h *ProposalHandler) ListByGroup(c *gin.Context) {
	groupID, err := strconv.ParseUint(c.Param("group_id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, fail(4001, "无效群组ID"))
		return
	}

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))

	proposals, total, err := h.proposalService.GetByGroupID(c.Request.Context(), groupID, page, size)
	if err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, success(gin.H{
		"list":  proposals,
		"total": total,
		"page":  page,
		"size":  size,
	}))
}

// Submit 提交提案
func (h *ProposalHandler) Submit(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)

	var req struct {
		UserID  uint64 `json:"user_id" binding:"required"`
		Comment string `json:"comment"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, fail(4001, err.Error()))
		return
	}

	if err := h.proposalService.Submit(c.Request.Context(), id, req.UserID, req.Comment); err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, success(nil))
}

// Approve 同意
func (h *ProposalHandler) Approve(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)

	var req service.ApproveRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, fail(4001, err.Error()))
		return
	}

	if err := h.proposalService.Approve(c.Request.Context(), id, req); err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, success(nil))
}

// Counter 反提案
func (h *ProposalHandler) Counter(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)

	var req service.CounterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, fail(4001, err.Error()))
		return
	}

	if err := h.proposalService.Counter(c.Request.Context(), id, req); err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, success(nil))
}

// AcceptCounter 接受反提案
func (h *ProposalHandler) AcceptCounter(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)

	var req struct {
		UserID  uint64 `json:"user_id" binding:"required"`
		Comment string `json:"comment"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, fail(4001, err.Error()))
		return
	}

	if err := h.proposalService.AcceptCounter(c.Request.Context(), id, req.UserID, req.Comment); err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, success(nil))
}

// Execute 执行
func (h *ProposalHandler) Execute(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)

	var req struct {
		UserID  uint64 `json:"user_id" binding:"required"`
		Comment string `json:"comment"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, fail(4001, err.Error()))
		return
	}

	if err := h.proposalService.Execute(c.Request.Context(), id, req.UserID, req.Comment); err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, success(nil))
}

// UploadProof 上传凭证
func (h *ProposalHandler) UploadProof(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)

	var req struct {
		UserID   uint64 `json:"user_id" binding:"required"`
		ProofURL string `json:"proof_url" binding:"required"`
		Comment  string `json:"comment"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, fail(4001, err.Error()))
		return
	}

	if err := h.proposalService.UploadProof(c.Request.Context(), id, req.UserID, req.ProofURL, req.Comment); err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, success(nil))
}

// MarkParticipantPaid 标记参与人已支付
func (h *ProposalHandler) MarkParticipantPaid(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)

	var req struct {
		UserID        uint64 `json:"user_id" binding:"required"`
		ParticipantID uint64 `json:"participant_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, fail(4001, err.Error()))
		return
	}

	if err := h.proposalService.MarkParticipantPaid(c.Request.Context(), id, req.ParticipantID, req.UserID); err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, success(nil))
}

// MarkPaid 标记完成
func (h *ProposalHandler) MarkPaid(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)

	var req struct {
		UserID  uint64 `json:"user_id" binding:"required"`
		Comment string `json:"comment"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, fail(4001, err.Error()))
		return
	}

	if err := h.proposalService.MarkPaid(c.Request.Context(), id, req.UserID, req.Comment); err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, success(nil))
}

// Cancel 取消
func (h *ProposalHandler) Cancel(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)

	var req struct {
		UserID  uint64 `json:"user_id" binding:"required"`
		Comment string `json:"comment"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, fail(4001, err.Error()))
		return
	}

	if err := h.proposalService.Cancel(c.Request.Context(), id, req.UserID, req.Comment); err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, success(nil))
}

// History 获取历史
func (h *ProposalHandler) History(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)

	history, err := h.proposalService.GetHistory(c.Request.Context(), id)
	if err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, success(history))
}

// handleError 统一错误处理
func handleError(c *gin.Context, err error) {
	switch err {
	case domain.ErrProposalNotFound:
		c.JSON(http.StatusNotFound, fail(4004, "提案不存在"))
	case domain.ErrInvalidTransition:
		c.JSON(http.StatusBadRequest, fail(4002, err.Error()))
	case domain.ErrConcurrentModification:
		c.JSON(http.StatusConflict, fail(4005, err.Error()))
	case domain.ErrPermissionDenied:
		c.JSON(http.StatusForbidden, fail(4003, err.Error()))
	default:
		c.JSON(http.StatusInternalServerError, fail(5000, err.Error()))
	}
}
```

#### internal/api/router.go
```go
package api

import (
	"awesomeProject02/internal/api/handler"

	"github.com/gin-gonic/gin"
)

func SetupRouter(
	proposalHandler *handler.ProposalHandler,
) *gin.Engine {
	r := gin.Default()

	// 健康检查
	r.GET("/health", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "ok"})
	})

	api := r.Group("/api/v1")
	{
		// 提案
		proposals := api.Group("/proposals")
		{
			proposals.POST("", proposalHandler.Create)
			proposals.GET("/:id", proposalHandler.Get)
			proposals.GET("/:id/history", proposalHandler.History)

			// 状态流转
			proposals.POST("/:id/submit", proposalHandler.Submit)
			proposals.POST("/:id/approve", proposalHandler.Approve)
			proposals.POST("/:id/counter", proposalHandler.Counter)
			proposals.POST("/:id/accept", proposalHandler.AcceptCounter)
			proposals.POST("/:id/execute", proposalHandler.Execute)
			proposals.POST("/:id/upload-proof", proposalHandler.UploadProof)
			proposals.POST("/:id/mark-paid", proposalHandler.MarkPaid)
			proposals.POST("/:id/mark-participant-paid", proposalHandler.MarkParticipantPaid)
			proposals.POST("/:id/cancel", proposalHandler.Cancel)
		}

		// 群组
		groups := api.Group("/groups")
		{
			groups.GET("/:group_id/proposals", proposalHandler.ListByGroup)
		}
	}

	return r
}
```

#### internal/api/middleware/error.go
```go
package middleware

import (
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func ErrorHandler(log *zap.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()

		if len(c.Errors) > 0 {
			for _, err := range c.Errors {
				log.Error("request error",
					zap.String("path", c.Request.URL.Path),
					zap.Error(err),
				)
			}
		}
	}
}
```

---

### 6. 入口文件

#### cmd/server/main.go
```go
package main

import (
	"awesomeProject02/internal/api"
	"awesomeProject02/internal/api/handler"
	"awesomeProject02/internal/domain"
	"awesomeProject02/internal/infra/config"
	"awesomeProject02/internal/infra/database"
	"awesomeProject02/internal/infra/logger"
	"awesomeProject02/internal/repository"
	"awesomeProject02/internal/service"
	"log"
	"strconv"

	"go.uber.org/zap"
)

func main() {
	// 1. 加载配置
	if err := config.Load("./configs/config.yaml"); err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}

	// 2. 初始化日志
	if err := logger.Init(config.C.Log.Level, config.C.Log.Format); err != nil {
		log.Fatalf("初始化日志失败: %v", err)
	}
	defer logger.Sync()

	logger.L.Info("服务启动中...")

	// 3. 初始化数据库
	if err := database.Init(&config.C.Database, logger.L); err != nil {
		logger.L.Fatal("初始化数据库失败", zap.Error(err))
	}

	// 4. 自动迁移
	if err := database.AutoMigrate(
		&domain.Proposal{},
		&domain.Participant{},
		&domain.StateLog{},
	); err != nil {
		logger.L.Fatal("数据库迁移失败", zap.Error(err))
	}

	// 5. 初始化仓库
	proposalRepo := repository.NewProposalRepository(database.DB)
	stateLogRepo := repository.NewStateLogRepository(database.DB)

	// 6. 初始化服务
	proposalService := service.NewProposalService(proposalRepo, stateLogRepo)

	// 7. 初始化处理器
	proposalHandler := handler.NewProposalHandler(proposalService)

	// 8. 设置路由
	r := api.SetupRouter(proposalHandler)

	// 9. 启动服务
	addr := ":" + strconv.Itoa(config.C.Server.Port)
	logger.L.Info("服务启动成功", zap.String("addr", addr))
	if err := r.Run(addr); err != nil {
		logger.L.Fatal("服务启动失败", zap.Error(err))
	}
}
```

---

## Phase 2: 核心闭环 (进阶功能)

### 7. 完善状态机副作用

需要在 `state_machine.go` 中补充 SideEffect 的具体实现：

```go
// 修改 PENDING_REVIEW -> CONSENSUS_REACHED 的 SideEffect
SideEffect: func(p *domain.Proposal, payload map[string]interface{}) error {
    // 更新参与人投票状态
    actorID := payload["actor_id"].(uint64)
    participant := p.GetParticipant(actorID)
    if participant != nil {
        participant.VoteStatus = domain.VoteApproved
    }
    return nil
},
```

### 8. 支付结算流程补充

在 `proposal_service.go` 中添加更多支付相关逻辑：

```go
// UpdatePaymentStatus 更新支付状态 (参与人调用)
func (s *ProposalService) UpdatePaymentStatus(ctx context.Context, proposalID, userID uint64, paid decimal.Decimal) error {
    return s.proposalRepo.Transaction(ctx, func(tx *gorm.DB) error {
        p, err := repository.NewProposalRepository(tx).FindByIDWithParticipants(ctx, proposalID)
        if err != nil {
            return err
        }

        participant := p.GetParticipant(userID)
        if participant == nil {
            return errors.New("不是该提案的参与人")
        }

        participant.PaidAmount = paid
        if paid.GreaterThanOrEqual(participant.ExpectedAmount) {
            participant.PaymentStatus = domain.PaymentPaid
        } else {
            participant.PaymentStatus = domain.PaymentPartial
        }

        return tx.Model(&domain.Participant{}).
            Where("id = ?", participant.ID).
            Updates(map[string]interface{}{
                "paid_amount":    participant.PaidAmount,
                "payment_status": participant.PaymentStatus,
            }).Error
    })
}
```

---

## Phase 3: 增强功能

### 9. 超时处理

#### internal/service/timeout_checker.go
```go
package service

import (
	"awesomeProject02/internal/domain"
	"awesomeProject02/internal/repository"
	"context"
	"time"

	"go.uber.org/zap"
)

// TimeoutChecker 超时检查器
type TimeoutChecker struct {
	proposalRepo repository.ProposalRepository
	stateMachine *StateMachine
	log          *zap.Logger
}

func NewTimeoutChecker(
	proposalRepo repository.ProposalRepository,
	stateMachine *StateMachine,
	log *zap.Logger,
) *TimeoutChecker {
	return &TimeoutChecker{
		proposalRepo: proposalRepo,
		stateMachine: stateMachine,
		log:          log,
	}
}

// CheckExpiredProposals 检查过期提案
func (tc *TimeoutChecker) CheckExpiredProposals(ctx context.Context) error {
	// 查询已过期的待审核提案
	now := time.Now()

	// 这里简化处理，实际应该在数据库中查询
	// SELECT * FROM proposals WHERE status = 'PENDING_REVIEW' AND expires_at < ?

	tc.log.Info("检查过期提案", zap.Time("now", now))
	return nil
}
```

### 10. 通知系统 (可选)

#### internal/service/notification.go
```go
package service

import (
	"awesomeProject02/internal/domain"
	"go.uber.org/zap"
)

// Notifier 通知器接口
type Notifier interface {
	NotifyProposalCreated(p *domain.Proposal)
	NotifyProposalApproved(p *domain.Proposal, userID uint64)
	NotifyProposalCountered(p *domain.Proposal, userID uint64)
	NotifyProposalSettled(p *domain.Proposal)
}

// LoggerNotifier 日志通知器 (默认实现)
type LoggerNotifier struct {
	log *zap.Logger
}

func NewLoggerNotifier(log *zap.Logger) *LoggerNotifier {
	return &LoggerNotifier{log: log}
}

func (n *LoggerNotifier) NotifyProposalCreated(p *domain.Proposal) {
	n.log.Info("提案已创建",
		zap.Uint64("proposal_id", p.ID),
		zap.String("title", p.Title),
	)
}

func (n *LoggerNotifier) NotifyProposalApproved(p *domain.Proposal, userID uint64) {
	n.log.Info("提案已被同意",
		zap.Uint64("proposal_id", p.ID),
		zap.Uint64("user_id", userID),
	)
}

func (n *LoggerNotifier) NotifyProposalCountered(p *domain.Proposal, userID uint64) {
	n.log.Info("提案收到反提案",
		zap.Uint64("proposal_id", p.ID),
		zap.Uint64("user_id", userID),
	)
}

func (n *LoggerNotifier) NotifyProposalSettled(p *domain.Proposal) {
	n.log.Info("提案已结清",
		zap.Uint64("proposal_id", p.ID),
	)
}
```

---

## 测试示例

### tests/proposal_test.go
```go
package tests

import (
	"awesomeProject02/internal/domain"
	"awesomeProject02/internal/service"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
)

func TestSplitCalculator_Equal(t *testing.T) {
	calc := service.NewSplitCalculator()

	total := decimal.NewFromInt(3000)
	inputs := []service.SplitInput{
		{UserID: 1},
		{UserID: 2},
		{UserID: 3},
	}

	results, err := calc.Calculate(total, domain.SplitEqual, inputs)
	assert.NoError(t, err)
	assert.Len(t, results, 3)

	// 每人 1000
	for _, r := range results {
		assert.Equal(t, decimal.NewFromInt(1000), r.Amount)
	}
}

func TestSplitCalculator_Fixed(t *testing.T) {
	calc := service.NewSplitCalculator()

	total := decimal.NewFromInt(1000)
	fixed200 := decimal.NewFromInt(200)
	inputs := []service.SplitInput{
		{UserID: 1, FixedAmount: &fixed200}, // 固定200
		{UserID: 2},                         // 剩余400
		{UserID: 3},                         // 剩余400
	}

	results, err := calc.Calculate(total, domain.SplitFixed, inputs)
	assert.NoError(t, err)
	assert.Len(t, results, 3)

	// 验证结果
	for _, r := range results {
		if r.UserID == 1 {
			assert.Equal(t, decimal.NewFromInt(200), r.Amount)
		} else {
			assert.Equal(t, decimal.NewFromInt(400), r.Amount)
		}
	}
}
```

---

## 文件清单 (创建顺序)

```
1.  go.mod
2.  configs/config.yaml
3.  internal/infra/config/config.go
4.  internal/infra/logger/logger.go
5.  internal/infra/database/db.go
6.  internal/domain/state.go
7.  internal/domain/proposal.go
8.  internal/domain/participant.go
9.  internal/domain/state_log.go
10. internal/domain/errors.go
11. internal/repository/proposal_repo.go
12. internal/repository/state_log_repo.go
13. internal/service/split_calculator.go
14. internal/service/state_machine.go
15. internal/service/proposal_service.go
16. internal/api/handler/proposal_handler.go
17. internal/api/router.go
18. internal/api/middleware/error.go
19. cmd/server/main.go
```

---

## 运行步骤

```bash
# 1. 启动 PostgreSQL (Docker)
docker run -d --name court-db \
  -e POSTGRES_USER=court_user \
  -e POSTGRES_PASSWORD=court_pass \
  -e POSTGRES_DB=court_db \
  -p 5432:5432 \
  postgres:15

# 2. 初始化模块
go mod init awesomeProject02 2>/dev/null || true
go mod tidy

# 3. 运行服务
go run cmd/server/main.go

# 4. 测试 API
curl -X POST http://localhost:8080/api/v1/proposals \
  -H "Content-Type: application/json" \
  -d '{
    "group_id": 1,
    "initiator_id": 1,
    "title": "客厅电视采购",
    "total_amount": "3000.00",
    "split_strategy": "EQUAL",
    "participants": [
      {"user_id": 1},
      {"user_id": 2},
      {"user_id": 3}
    ]
  }'
```
