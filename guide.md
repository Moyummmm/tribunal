# 后端开发指导书

## 一、技术选型

| 层级 | 选型 | 说明 |
|------|------|------|
| 框架 | **Gin** | 轻量、高性能，社区成熟 |
| ORM | **GORM** | 支持乐观锁、Hook，Go生态主流 |
| 数据库 | **SQLite** → **PostgreSQL** | 开发用SQLite，生产用PG |
| 配置 | **Viper** | 支持多格式、环境变量 |
| 日志 | **Zap** | 高性能结构化日志 |
| 校验 | **Validator** | 配合Gin的binding使用 |
| 测试 | **Testify** + **httpexpect** | 单元+集成测试 |

---

## 二、项目目录结构

```
├── cmd/
│   └── server/              # 应用入口
│       └── main.go
├── internal/                # 私有代码
│   ├── domain/              # 领域模型 (核心!)
│   │   ├── proposal.go      # Proposal实体
│   │   ├── participant.go   # Participant实体
│   │   ├── state.go         # 状态枚举与接口
│   │   └── events.go        # 事件定义
│   ├── service/             # 业务逻辑层
│   │   ├── proposal_service.go
│   │   └── state_machine.go # 状态机实现
│   ├── repository/          # 数据访问层
│   │   ├── proposal_repo.go
│   │   └── state_log_repo.go
│   ├── api/                 # HTTP接口层
│   │   ├── handler/
│   │   ├── middleware/
│   │   └── router.go
│   └── infrastructure/      # 基础设施
│       ├── config/
│       ├── database/
│       └── logger/
├── pkg/                     # 公共库
│   ├── errors/              # 自定义错误
│   └── utils/
├── migrations/              # 数据库迁移
├── tests/                   # 集成测试
└── configs/                 # 配置文件
```

**为什么要这样分层？**
- `domain/` 放核心业务逻辑，不依赖任何外部框架
- `service/` 编排领域对象完成用例
- `repository/` 封装数据访问，便于测试时mock
- 状态机必须在 `domain/` 或 `service/` 中实现，保证业务规则不被绕过

---

## 三、状态机实现方案 (核心!)

### 3.1 状态定义

```go
// internal/domain/state.go
type ProposalStatus string

const (
    StatusDraft             ProposalStatus = "DRAFT"
    StatusPendingReview     ProposalStatus = "PENDING_REVIEW"
    StatusNegotiating       ProposalStatus = "NEGOTIATING"
    StatusConsensusReached  ProposalStatus = "CONSENSUS_REACHED"
    StatusAwaitingFulfill   ProposalStatus = "AWAITING_FULFILLMENT"
    StatusAwaitingSettle    ProposalStatus = "AWAITING_SETTLEMENT"
    StatusSettled           ProposalStatus = "SETTLED"
    StatusRejected          ProposalStatus = "REJECTED"
    StatusCancelled         ProposalStatus = "CANCELLED"
)

type Event string

const (
    EventSubmit         Event = "SUBMIT"
    EventApprove        Event = "APPROVE"
    EventCounter        Event = "COUNTER"
    EventAcceptCounter  Event = "ACCEPT_COUNTER"
    EventExecute        Event = "EXECUTE"
    EventUploadProof    Event = "UPLOAD_PROOF"
    EventMarkPaid       Event = "MARK_PAID"
    EventReject         Event = "REJECT"
    EventCancel         Event = "CANCEL"
    EventTimeout        Event = "TIMEOUT"
)
```

### 3.2 状态流转配置表

**不要写 if-else 堆砌！** 用表驱动的方式定义合法流转：

```go
// internal/service/state_machine.go

type Transition struct {
    From       domain.ProposalStatus
    Event      domain.Event
    To         domain.ProposalStatus
    Guard      func(proposal *domain.Proposal, actor uint64) error  // 前置条件检查
    SideEffect func(proposal *domain.Proposal) error                // 成功后副作用
}

var transitions = []Transition{
    // DRAFT -> PENDING_REVIEW (提交)
    {
        From:  domain.StatusDraft,
        Event: domain.EventSubmit,
        To:    domain.StatusPendingReview,
        Guard: func(p *domain.Proposal, actor uint64) error {
            if len(p.Participants) == 0 {
                return errors.New("至少需要一个参与人")
            }
            return nil
        },
    },
    // PENDING_REVIEW -> CONSENSUS_REACHED (同意，且所有人都同意了)
    {
        From:  domain.StatusPendingReview,
        Event: domain.EventApprove,
        To:    domain.StatusConsensusReached,
        Guard: func(p *domain.Proposal, actor uint64) error {
            // 检查actor是参与人
            // 标记该参与人已同意
            // 检查是否所有人都已同意
            return nil
        },
    },
    // PENDING_REVIEW -> NEGOTIATING (反提案)
    {
        From:  domain.StatusPendingReview,
        Event: domain.EventCounter,
        To:    domain.StatusNegotiating,
        Guard: func(p *domain.Proposal, actor uint64) error {
            // 验证新金额/比例有效
            return nil
        },
    },
    // NEGOTIATING -> CONSENSUS_REACHED (接受妥协)
    {
        From:  domain.StatusNegotiating,
        Event: domain.EventAcceptCounter,
        To:    domain.StatusConsensusReached,
        Guard: func(p *domain.Proposal, actor uint64) error {
            if actor != p.InitiatorID {
                return errors.New("只有发起人可接受反提案")
            }
            return nil
        },
    },
    // ... 其他流转规则
}
```

### 3.3 状态机执行器

```go
// internal/service/state_machine.go

type StateMachine struct {
    repo ProposalRepository
}

func (sm *StateMachine) Trigger(
    ctx context.Context,
    proposalID uint64,
    event domain.Event,
    actorID uint64,
    payload map[string]interface{},
) error {
    return sm.repo.Transaction(ctx, func(tx *gorm.DB) error {
        // 1. 获取提案 (带乐观锁)
        p, err := sm.repo.FindByIDForUpdate(ctx, proposalID)
        if err != nil {
            return err
        }

        // 2. 查找合法流转
        txDef := sm.findTransition(p.Status, event)
        if txDef == nil {
            return fmt.Errorf("当前状态 %s 不允许事件 %s", p.Status, event)
        }

        // 3. 执行Guard检查
        if err := txDef.Guard(p, actorID); err != nil {
            return fmt.Errorf("前置条件不满足: %w", err)
        }

        oldStatus := p.Status

        // 4. 更新状态 (乐观锁)
        p.Status = txDef.To
        p.Version++

        if err := sm.repo.Update(ctx, p); err != nil {
            if errors.Is(err, gorm.ErrOptimisticLock) {
                return errors.New("提案已被他人更新，请刷新重试")
            }
            return err
        }

        // 5. 记录审计日志
        log := &domain.StateLog{
            ProposalID: p.ID,
            OperatorID: actorID,
            OldStatus:  oldStatus,
            NewStatus:  txDef.To,
            Event:      event,
            Comment:    payload["comment"].(string),
        }
        if err := sm.repo.SaveStateLog(ctx, log); err != nil {
            return err
        }

        // 6. 执行副作用
        if txDef.SideEffect != nil {
            if err := txDef.SideEffect(p); err != nil {
                // 副作用失败，已记录日志但不回滚状态
                // 可发送到死信队列人工处理
            }
        }

        return nil
    })
}
```

---

## 四、数据库设计

### 4.1 表结构

```sql
-- proposals 提案主表
CREATE TABLE proposals (
    id              BIGINT PRIMARY KEY AUTOINCREMENT,
    group_id        BIGINT NOT NULL,
    initiator_id    BIGINT NOT NULL,
    title           VARCHAR(255) NOT NULL,
    description     TEXT,
    total_amount    DECIMAL(15,2) NOT NULL,
    status          VARCHAR(32) NOT NULL DEFAULT 'DRAFT',
    split_strategy  VARCHAR(32) DEFAULT 'EQUAL', -- EQUAL, PERCENTAGE, FIXED
    version         INTEGER NOT NULL DEFAULT 0,  -- 乐观锁版本号
    expires_at      TIMESTAMP,
    created_at      TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at      TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

-- proposal_participants 参与人表
CREATE TABLE proposal_participants (
    id              BIGINT PRIMARY KEY AUTOINCREMENT,
    proposal_id     BIGINT NOT NULL REFERENCES proposals(id) ON DELETE CASCADE,
    user_id         BIGINT NOT NULL,
    expected_amount DECIMAL(15,2) NOT NULL,
    paid_amount     DECIMAL(15,2) DEFAULT 0,
    vote_status     VARCHAR(32) DEFAULT 'PENDING', -- PENDING, APPROVED, COUNTERED
    payment_status  VARCHAR(32) DEFAULT 'UNPAID',  -- UNPAID, PAID
    counter_amount  DECIMAL(15,2),                 -- 反提案金额
    UNIQUE(proposal_id, user_id)
);

-- proposal_state_logs 状态审计表 (Append-Only!)
CREATE TABLE proposal_state_logs (
    id              BIGINT PRIMARY KEY AUTOINCREMENT,
    proposal_id     BIGINT NOT NULL REFERENCES proposals(id) ON DELETE CASCADE,
    operator_id     BIGINT NOT NULL,
    old_status      VARCHAR(32) NOT NULL,
    new_status      VARCHAR(32) NOT NULL,
    event           VARCHAR(32) NOT NULL,
    comment         TEXT,
    created_at      TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

-- 索引优化查询
CREATE INDEX idx_proposals_group ON proposals(group_id);
CREATE INDEX idx_proposals_status ON proposals(status);
CREATE INDEX idx_state_logs_proposal ON proposal_state_logs(proposal_id);
```

### 4.2 乐观锁实现 (GORM)

```go
// internal/domain/proposal.go
type Proposal struct {
    ID             uint64    `gorm:"primaryKey"`
    GroupID        uint64    `gorm:"not null;index"`
    InitiatorID    uint64    `gorm:"not null"`
    Title          string    `gorm:"size:255;not null"`
    TotalAmount    decimal.Decimal `gorm:"type:decimal(15,2);not null"`
    Status         ProposalStatus  `gorm:"size:32;not null;default:'DRAFT'"`
    SplitStrategy  string          `gorm:"size:32;default:'EQUAL'"`
    Version        int             `gorm:"not null;default:0"` // 乐观锁
    ExpiresAt      *time.Time
    CreatedAt      time.Time
    UpdatedAt      time.Time

    Participants   []Participant `gorm:"foreignKey:ProposalID"`
}

// UpdateWithOptimisticLock 乐观锁更新
func (r *proposalRepo) Update(ctx context.Context, p *domain.Proposal) error {
    result := r.db.Model(p).
        Where("id = ? AND version = ?", p.ID, p.Version-1).
        Updates(map[string]interface{}{
            "status":     p.Status,
            "version":    p.Version,
            "updated_at": time.Now(),
        })

    if result.RowsAffected == 0 {
        return ErrConcurrentModification
    }
    return result.Error
}
```

---

## 五、API设计规范

### 5.1 RESTful 端点

```
POST   /api/v1/proposals                  # 创建提案
GET    /api/v1/proposals/:id              # 获取提案详情
POST   /api/v1/proposals/:id/submit       # 提交提案 (DRAFT -> PENDING)
POST   /api/v1/proposals/:id/approve      # 同意
POST   /api/v1/proposals/:id/counter      # 发起反提案
POST   /api/v1/proposals/:id/accept       # 接受反提案
POST   /api/v1/proposals/:id/execute      # 开始执行
POST   /api/v1/proposals/:id/upload-proof # 上传凭证
POST   /api/v1/proposals/:id/mark-paid    # 标记已支付
POST   /api/v1/proposals/:id/cancel       # 取消
GET    /api/v1/proposals/:id/history      # 获取状态流转历史

GET    /api/v1/groups/:id/proposals       # 获取群组下的提案列表
```

### 5.2 统一响应格式

```go
// 成功响应
{
    "code": 200,
    "data": { ... },
    "message": "success"
}

// 错误响应
{
    "code": 4002,
    "data": null,
    "message": "当前状态不允许此操作"
}

// 状态码设计 (4xxx 业务错误)
// 4001 - 参数错误
// 4002 - 非法状态流转
// 4003 - 权限不足
// 4004 - 资源不存在
// 4005 - 并发冲突 (版本号过期)
// 4006 - 业务规则违反
```

### 5.3 关键接口示例

**创建提案：**
```go
// POST /api/v1/proposals
{
    "group_id": 1,
    "title": "客厅电视采购",
    "description": "买个55寸的放客厅",
    "total_amount": "3000.00",
    "split_strategy": "EQUAL",
    "participants": [
        {"user_id": 2, "expected_amount": "1000.00"},
        {"user_id": 3, "expected_amount": "1000.00"}
    ],
    "expires_at": "2025-04-10T00:00:00Z"
}
```

**发起反提案：**
```go
// POST /api/v1/proposals/:id/counter
{
    "new_amount": "1500.00",        // 新总金额
    "new_split": [                  // 新的分摊方案
        {"user_id": 1, "amount": "750.00"},
        {"user_id": 2, "amount": "375.00"},
        {"user_id": 3, "amount": "375.00"}
    ],
    "comment": "电视太贵了，买个1500的就行"
}
```

---

## 六、分摊计算引擎

```go
// internal/service/split_calculator.go

type SplitStrategy string

const (
    SplitEqual      SplitStrategy = "EQUAL"
    SplitPercentage SplitStrategy = "PERCENTAGE"
    SplitFixed      SplitStrategy = "FIXED"
)

type SplitCalculator struct{}

func (c *SplitCalculator) Calculate(
    total decimal.Decimal,
    strategy SplitStrategy,
    inputs []SplitInput,
) ([]SplitResult, error) {
    switch strategy {
    case SplitEqual:
        return c.calculateEqual(total, inputs)
    case SplitPercentage:
        return c.calculatePercentage(total, inputs)
    case SplitFixed:
        return c.calculateFixed(total, inputs)
    default:
        return nil, errors.New("未知的分摊策略")
    }
}

// 均摊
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

// 固定金额：某人出固定额度，剩余均摊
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

    remaining := total.Sub(fixedSum)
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
        remainingResults, _ := c.calculateEqual(remaining, remainingUsers)
        results = append(results, remainingResults...)
    }

    return results, nil
}
```

---

## 七、开发顺序建议

**Phase 1 - 最小可用 (MVP)**
1. 项目脚手架搭建 (Gin + GORM + Zap)
2. 数据库表迁移脚本
3. Proposal CRUD API
4. 基础状态机 (Draft → Pending → Consensus)
5. 简单均摊逻辑

**Phase 2 - 核心闭环**
1. 完整状态机实现 (所有状态流转)
2. 乐观锁并发控制
3. 状态审计日志
4. 反提案/协商功能

**Phase 3 - 增强**
1. 多种分摊策略
2. 支付结算流程
3. 过期/超时处理
4. 通知系统集成

---

## 八、关键测试场景

```go
// internal/service/state_machine_test.go

func TestStateMachine_ConcurrentApprove(t *testing.T) {
    // 模拟B和C同时点击同意
    // 验证：只有一个成功，另一个返回并发冲突错误
}

func TestStateMachine_InvalidTransition(t *testing.T) {
    // 尝试从 SETTLED 发送 REJECT 事件
    // 验证：返回非法状态流转错误
}

func TestSplitCalculator_FixedAmount(t *testing.T) {
    // 总金额 1000，B固定出200，剩余A和C均摊
    // 期望：A:400, B:200, C:400
}
```

---

## 九、注意事项

1. **状态机是核心** - 所有状态流转必须经过状态机，不能绕过
2. **审计日志不可删改** - 这是防扯皮的法律依据
3. **乐观锁必须加** - 并发场景下脏写会导致状态混乱
4. **金额用 decimal** - 不要用 float，避免精度问题
5. **事务边界** - 状态变更 + 日志记录必须在同一事务
6. **副作用可失败** - 通知/邮件失败不应影响主流程

---

> 有任何设计决策不确定的地方，停下来讨论！不要假设动机 🎯
