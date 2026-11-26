package model

import (
	"time"

	"gorm.io/gorm"
)

// SettingWorkflowSeeded 标记工作流菜单和示例流程已写入，之后删除它们不会再被重建
const SettingWorkflowSeeded = "workflow_seeded"

// 流程实例状态
const (
	WfRunning   = "running"   // 审批中
	WfApproved  = "approved"  // 已通过（到达成功结束）
	WfRejected  = "rejected"  // 已驳回（驳回终止或到达失败结束）
	WfReturned  = "returned"  // 已退回发起人，待重新提交
	WfWithdrawn = "withdrawn" // 发起人已撤回
	WfCanceled  = "canceled"  // 已作废
	WfError     = "error"     // 自动节点执行出错，待管理员重试
)

// 审批任务状态
const (
	WfTaskPending     = "pending"
	WfTaskApproved    = "approved"
	WfTaskRejected    = "rejected"
	WfTaskReturned    = "returned"
	WfTaskTransferred = "transferred"
	WfTaskCanceled    = "canceled" // 或签时他人已处理、流程被撤回或作废等
)

// 节点运行状态
const (
	WfRunActive   = "active"   // 审批节点等待处理
	WfRunWaiting  = "waiting"  // 合并节点等待其他分支，或 HTTP 节点等待执行
	WfRunDone     = "done"
	WfRunCanceled = "canceled"
	WfRunFailed   = "failed"
)

// WfDefinition 为流程定义；Graph、Form 为草稿，发布时快照成 WfVersion，运行中的实例始终使用发起时的版本
type WfDefinition struct {
	ID          uint   `json:"id" gorm:"primaryKey"`
	Name        string `json:"name" gorm:"size:64;uniqueIndex"`
	Category    string `json:"category" gorm:"size:32;index"`
	Description string `json:"description" gorm:"size:255"`
	Icon        string `json:"icon" gorm:"size:32"`
	Color       string `json:"color" gorm:"size:16"`
	Sort        int    `json:"sort"`
	// Enabled 为 false 时不能发起新申请，已发起的实例不受影响
	Enabled bool   `json:"enabled"`
	Graph   string `json:"-"`
	Form    string `json:"-"`
	// Version 为最新发布的版本号，0 表示从未发布；Dirty 表示草稿在发布后又被修改
	Version   int       `json:"version"`
	VersionID uint      `json:"versionId"`
	Dirty     bool      `json:"dirty"`
	SeedKey   string    `json:"-" gorm:"size:32;index"`
	CreatedBy uint      `json:"createdBy"`
	UpdatedBy uint      `json:"updatedBy"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// WfVersion 为发布后不可修改的流程快照
type WfVersion struct {
	ID           uint      `json:"id" gorm:"primaryKey"`
	DefinitionID uint      `json:"definitionId" gorm:"uniqueIndex:idx_wf_version"`
	Version      int       `json:"version" gorm:"uniqueIndex:idx_wf_version"`
	Name         string    `json:"name"`
	Graph        string    `json:"-"`
	Form         string    `json:"-"`
	Remark       string    `json:"remark" gorm:"size:255"`
	CreatedBy    uint      `json:"createdBy"`
	CreatedAt    time.Time `json:"createdAt"`
}

// WfInstance 为一次申请；Revision 用于乐观锁，每次推进流程都会加一
type WfInstance struct {
	ID           uint   `json:"id" gorm:"primaryKey"`
	DefinitionID uint   `json:"definitionId" gorm:"index"`
	VersionID    uint   `json:"versionId" gorm:"index"`
	Version      int    `json:"version"`
	Name         string `json:"name"`
	Category     string `json:"category"`
	Title        string `json:"title"`
	InitiatorID  uint   `json:"initiatorId" gorm:"index"`
	DeptID       uint   `json:"deptId"`
	Status       string `json:"status" gorm:"size:16;index"`
	Form         string `json:"-"`
	Vars         string `json:"-"`
	// Assignees 为发起人自选的审批人，键为节点ID
	Assignees string `json:"-"`
	// Current 为当前所在节点名称，仅用于列表展示
	Current    string     `json:"current"`
	Error      string     `json:"error"`
	Revision   int        `json:"-" gorm:"not null;default:0"`
	CreatedAt  time.Time  `json:"createdAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`
	FinishedAt *time.Time `json:"finishedAt"`
}

// WfNodeRun 为节点的一次执行。Scope 为节点所在的并行分支路径，驳回时据此只取消受影响分支
type WfNodeRun struct {
	ID         uint   `json:"id" gorm:"primaryKey"`
	InstanceID uint   `json:"instanceId" gorm:"index"`
	NodeID     string `json:"nodeId" gorm:"size:64"`
	NodeType   string `json:"nodeType" gorm:"size:32"`
	NodeName   string `json:"nodeName"`
	ViaEdge    string `json:"viaEdge" gorm:"size:64"`
	Scope      string `json:"scope"`
	Status     string `json:"status" gorm:"size:16;index"`
	Mode       string `json:"mode" gorm:"size:16"`
	// Queue 为依次审批时尚未轮到的审批人，Arrived 为合并节点已到达的分支
	Queue     string     `json:"-"`
	Arrived   string     `json:"-"`
	Error     string     `json:"error"`
	CreatedAt time.Time  `json:"createdAt"`
	EndedAt   *time.Time `json:"endedAt"`
}

// WfTask 为分配给某个审批人的待办
type WfTask struct {
	ID         uint       `json:"id" gorm:"primaryKey"`
	InstanceID uint       `json:"instanceId" gorm:"index"`
	RunID      uint       `json:"runId" gorm:"index"`
	NodeID     string     `json:"nodeId" gorm:"size:64"`
	NodeName   string     `json:"nodeName"`
	AssigneeID uint       `json:"assigneeId" gorm:"index:idx_wf_task_assignee"`
	Status     string     `json:"status" gorm:"size:16;index:idx_wf_task_assignee"`
	Comment    string     `json:"comment"`
	FromUserID uint       `json:"fromUserId"`
	DueAt      *time.Time `json:"dueAt"`
	CreatedAt  time.Time  `json:"createdAt"`
	HandledAt  *time.Time `json:"handledAt"`
}

// WfAction 为审批历史，按时间顺序记录每一次操作
type WfAction struct {
	ID         uint      `json:"id" gorm:"primaryKey"`
	InstanceID uint      `json:"instanceId" gorm:"index"`
	TaskID     uint      `json:"taskId"`
	NodeID     string    `json:"nodeId" gorm:"size:64"`
	NodeName   string    `json:"nodeName"`
	UserID     uint      `json:"userId"`
	UserName   string    `json:"userName"`
	Action     string    `json:"action" gorm:"size:16"`
	Comment    string    `json:"comment"`
	ToNode     string    `json:"toNode"`
	Detail     string    `json:"detail"`
	CreatedAt  time.Time `json:"createdAt"`
}

func MigrateWorkflow(db *gorm.DB) error {
	return db.AutoMigrate(&WfDefinition{}, &WfVersion{}, &WfInstance{}, &WfNodeRun{}, &WfTask{}, &WfAction{}, &Setting{}, &Menu{})
}
