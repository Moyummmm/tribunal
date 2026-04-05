# 项目设计书：「家庭/团队微型法庭与提案引擎」

## 一、 产品定义与核心业务边界

- **定位：** 针对合租群体、伴侣或微型创业团队的多人协作与费用分摊系统。
- **核心理念：** 告别“先斩后奏”的直接记账，任何涉及多人利益的操作（如大额采购、制定卫生排班规则）都必须以“提案（Proposal）”形式发起，经过状态机严格流转，最终形成“契约（Contract）”并监督履约。
- **不做什么：** 不是聊天软件（不提供实时 IM），不是单纯的记账本（不记录个人私密账单）。

## 二、 核心用例（User Story）

以“合租室友 A 想买一台 3000 元的电视放客厅，要求 B 和 C 平摊”为例：

1. **发起提案：** A 创建提案，录入总金额 3000，期望分摊模式为均摊（A:1000, B:1000, C:1000），附加购买链接。
2. **审批与协商：**

    - B 点击「同意」。
    - C 觉得太贵，点击「发起协商（Counter-Offer）」，提议总预算降至 1500，或要求 A 承担 50%（A:1500, B:750, C:750）。
3. **达成共识：** A 接受 C 的妥协方案。此时系统状态自动判定所有节点达成一致，提案生效，进入履约期。
4. **履约闭环：** A 购买电视并上传小票，系统通知 B 和 C 打款。B、C 确认打款后，订单彻底结清。

* * *

## 三、 有限状态机（FSM）设计模型

这是整个系统的灵魂。状态流转必须遵循严格的数学逻辑映射：$f(State, Event, Conditions) \to New State$。

### 1. 状态枚举 (States)

- `DRAFT` (草稿)：提案初始化。
- `PENDING_REVIEW` (待审核)：等待干系人表态。
- `NEGOTIATING` (协商中)：有人提出异议，进入议价子循环。
- `CONSENSUS_REACHED` (已达成共识)：所有人同意，或者发起人接受了妥协方案。
- `REJECTED` (已否决)：提案被明确拒绝或超时未通过。
- `AWAITING_FULFILLMENT` (待履约)：（如购买商品）等待发起人完成前置动作。
- `AWAITING_SETTLEMENT` (待结算)：等待参与者支付款项。
- `SETTLED` (已结清)：生命周期终结，闭环。
- `CANCELLED` (已取消)：发起人主动撤回。

### 2. 状态流转矩阵 (Transition Matrix)

| **当前状态** | **触发事件 (Event)** | **权限要求** | **前置条件验证** | **下一状态** |
| --- | --- | --- | --- | --- |
| `DRAFT` | `SUBMIT` (提交) | 发起人 | 包含至少1个参与人 | `PENDING_REVIEW` |
| `PENDING_REVIEW` | `APPROVE` (同意) | 参与人 | 所有参与人都已同意 | `CONSENSUS_REACHED` |
| `PENDING_REVIEW` | `COUNTER` (反提案) | 参与人 | 提交了新的金额/比例 | `NEGOTIATING` |
| `NEGOTIATING` | `ACCEPT_COUNTER` | 发起人 | - | `CONSENSUS_REACHED` |
| `CONSENSUS_REACHED` | `EXECUTE` (去执行) | 发起人 | 需要实体采购的提案 | `AWAITING_FULFILLMENT` |
| `AWAITING_FULFILLMENT` | `UPLOAD_PROOF` (传凭证) | 发起人 | 上传了支付截图/收据 | `AWAITING_SETTLEMENT` |
| `AWAITING_SETTLEMENT` | `MARK_PAID` (确认收款) | 发起人 | 所有人的款项均已确认 | `SETTLED` |

* * *

## 四、 数据库表结构设计 (ER 模型)

为了支撑状态机和并发控制，数据库设计不能仅仅是增删改查，必须引入**审计日志**和**乐观锁机制**。

### 1. `proposals` (提案主表)

核心业务实体，必须包含 `version` 字段用于并发控制。

- `id`: BIGINT, PK
- `group_id`: BIGINT (关联群组ID)
- `initiator_id`: BIGINT (发起人ID)
- `title`: VARCHAR (如："客厅电视采购")
- `total_amount`: DECIMAL (总金额)
- `status`: VARCHAR (当前状态，如 'PENDING\_REVIEW')
- `version`: INT (乐观锁版本号，默认 0)
- `created_at`, `updated_at`

### 2. `proposal_participants` (参与人与分摊明细表)

记录每个节点在当前提案中的期望状态和实际状态。

- `id`: BIGINT, PK
- `proposal_id`: BIGINT, FK
- `user_id`: BIGINT
- `expected_amount`: DECIMAL (应摊金额)
- `vote_status`: VARCHAR ('PENDING', 'APPROVED', 'COUNTERED')
- `payment_status`: VARCHAR ('UNPAID', 'PAID')

### 3. `proposal_state_logs` (状态机流转审计表 - **极其重要**)

任何状态的跃迁（Update）都必须在这里留下不可篡改的 Append-Only 记录。这是排查问题和防扯皮的核心。

- `id`: BIGINT, PK
- `proposal_id`: BIGINT, FK
- `operator_id`: BIGINT (操作人ID)
- `old_status`: VARCHAR
- `new_status`: VARCHAR
- `event`: VARCHAR (触发动作，如 'APPROVE')
- `comment`: TEXT (留言，如："电视太贵了，买个1500的就行")
- `created_at`

* * *

## 五、 核心技术难点与解决方案

### 1. 并发控制（防脏写）

**场景：** 提案处于 `PENDING_REVIEW`。B 和 C 同时打开了 App，B 点击了“同意”（试图流转到 `CONSENSUS_REACHED`），C 几乎同时点击了“发起了协商”（试图流转到 `NEGOTIATING`）。如果不加控制，后执行的 SQL 会覆盖前者的状态，导致状态混乱。

**第一性原理解决方案：基于版本号的乐观锁 (Optimistic Locking)**

在执行 Update 操作时，强依赖 `version` 字段。
<response-element class="" ng-version="0.0.0-PLACEHOLDER"><!----><!----><!----><!----><!----><!----><code-block _nghost-ng-c1172265263="" class="ng-tns-c1172265263-31 ng-star-inserted"><!----><!----><div _ngcontent-ng-c1172265263="" class="code-block ng-tns-c1172265263-31 ng-animate-disabled ng-trigger ng-trigger-codeBlockRevealAnimation" jslog="223238;track:impression,attention;BardVeMetadataKey:[[&quot;r_4b206911c5e5472f&quot;,&quot;c_225f88976b6deb60&quot;,null,&quot;rc_d4581daee2d701ad&quot;,null,null,&quot;zh&quot;,null,1,null,null,1,0]]" data-hveid="0" decode-data-ved="1" data-ved="0CAAQhtANahcKEwi69LXk9NWTAxUAAAAAHQAAAAAQVA"><div _ngcontent-ng-c1172265263="" class="code-block-decoration header-formatted gds-title-s ng-tns-c1172265263-31 ng-star-inserted"><span _ngcontent-ng-c1172265263="" class="ng-tns-c1172265263-31">SQL</span><div _ngcontent-ng-c1172265263="" class="buttons ng-tns-c1172265263-31 ng-star-inserted"><!----><button _ngcontent-ng-c1172265263="" aria-label="复制代码" mat-icon-button="" mattooltip="复制代码" class="mdc-icon-button mat-mdc-icon-button mat-mdc-button-base mat-mdc-tooltip-trigger copy-button ng-tns-c1172265263-31 mat-unthemed ng-star-inserted" mat-ripple-loader-uninitialized="" mat-ripple-loader-class-name="mat-mdc-button-ripple" mat-ripple-loader-centered="" jslog="179062;track:generic_click,impression;BardVeMetadataKey:[[&quot;r_4b206911c5e5472f&quot;,&quot;c_225f88976b6deb60&quot;,null,&quot;rc_d4581daee2d701ad&quot;,null,null,&quot;zh&quot;,null,1,null,null,1,0]];mutable:true"><span class="mat-mdc-button-persistent-ripple mdc-icon-button__ripple"></span><mat-icon _ngcontent-ng-c1172265263="" role="img" fonticon="content_copy" class="mat-icon notranslate gds-icon-s google-symbols mat-ligature-font mat-icon-no-color" aria-hidden="true" data-mat-icon-type="font" data-mat-icon-name="content_copy"></mat-icon><!----><span class="mat-focus-indicator"></span><span class="mat-mdc-button-touch-target"></span></button><!----><!----></div><!----><!----></div><!----><div _ngcontent-ng-c1172265263="" class="formatted-code-block-internal-container ng-tns-c1172265263-31"><div _ngcontent-ng-c1172265263="" class="animated-opacity ng-tns-c1172265263-31"><pre _ngcontent-ng-c1172265263="" class="ng-tns-c1172265263-31"><code _ngcontent-ng-c1172265263="" role="text" data-test-id="code-content" class="code-container formatted ng-tns-c1172265263-31"><span class="hljs-comment">-- 假设 B 拿到的当前 version 是 5</span>UPDATE proposals <span class="hljs-keyword">SET</span> status <span class="hljs-operator">=</span> <span class="hljs-string">'CONSENSUS_REACHED'</span>, version <span class="hljs-operator">=</span> version <span class="hljs-operator">+</span> <span class="hljs-number">1</span> <span class="hljs-keyword">WHERE</span> id <span class="hljs-operator">=</span> <span class="hljs-number">123</span> <span class="hljs-keyword">AND</span> version <span class="hljs-operator">=</span> <span class="hljs-number">5</span>;</code></pre><!----></div></div></div><!----><!----><!----></code-block><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----><!----></response-element>
如果 C 的请求慢了 1 毫秒，当 C 的程序去执行 `WHERE id = 123 AND version = 5` 时，会发现受影响的行数为 0（因为 version 已经被 B 改成了 6）。此时系统抛出 `ConcurrentModificationException`，前端提示 C：“该提案状态已被他人更新，请刷新重试”。

### 2. 状态机的代码级实现 (State Pattern)

**严禁使用面向过程的 `if-else` 或 `switch-case` 堆砌逻辑**，例如 `if (status == PENDING_REVIEW && action == APPROVE) { ... }`，这会让代码在后期难以维护。

**架构建议：** 引入设计模式中的**状态模式 (State Pattern)**，或者使用开源的状态机框架（如 Java 的 Spring Statemachine，Go 的 stateless，Node.js 的 XState）。

将每一种状态封装成一个独立的类/模块，强制定义该状态下允许接收的 Event。如果向 `SETTLED` 状态发送 `REJECT` 事件，状态机应直接抛出 `IllegalStateException`。

### 3. 动态结算引擎 (扩展亮点)

当提案涉及多个人，且协商过程中金额不断变化时，硬编码分摊比例是行不通的。需要设计一个简易的规则引擎：

- 支持策略 1：**均摊 (Split Equally)** - 随总价浮动自动除以 N。
- 支持策略 2：**按比例 (Percentage)** - 如 A 50%, B 25%, C 25%。
- 支持策略 3：**固定金额 (Fixed Amount)** - B 声明“我最多只出 500，剩下的你们想办法”。此时算法需要确保总额验证通过。