package service

import (
	"context"
	"strings"
	"time"
)

type EmployeeDebugInput struct {
	Instruction string   `json:"instruction"`
	PackageIDs  []string `json:"package_ids"`
}
type EmployeeDebugTask struct {
	ID         string    `json:"task_id"`
	SessionID  string    `json:"session_id"`
	Actor      string    `json:"submitted_by"`
	ActorName  string    `json:"submitter_name"`
	PackageIDs []string  `json:"package_ids"`
	Status     string    `json:"status"`
	CreatedAt  time.Time `json:"created_at"`
}
type debugStore interface {
	CreateEmployeeDebug(context.Context, string, string, string, EmployeeDebugInput) (EmployeeDebugTask, error)
	EmployeeDebugTasks(context.Context, string, string, string, time.Time, string, int) ([]EmployeeDebugTask, error)
}

func (s *Service) CreateEmployeeDebug(ctx context.Context, w, actor, agent string, q EmployeeDebugInput) (EmployeeDebugTask, error) {
	if !ValidID(w) || !ValidID(actor) || !ValidID(agent) || strings.TrimSpace(q.Instruction) == "" || !validMessageText(q.Instruction, nil, nil) || q.PackageIDs == nil || len(q.PackageIDs) > 100 {
		return EmployeeDebugTask{}, Fail("invalid_argument", 400, "测试提示词或能力包无效")
	}
	seen := map[string]bool{}
	for _, id := range q.PackageIDs {
		if !ValidID(id) || seen[id] {
			return EmployeeDebugTask{}, Fail("invalid_argument", 400, "能力包 ID 无效或重复")
		}
		seen[id] = true
	}
	st, ok := s.Store.(debugStore)
	if !ok {
		return EmployeeDebugTask{}, Fail("dependency_unavailable", 503, "员工调试暂不可用")
	}
	return st.CreateEmployeeDebug(ctx, w, actor, agent, q)
}

func (s *Service) EmployeeDebugTasks(ctx context.Context, w, actor, agent, raw string, limit int) (Page[EmployeeDebugTask], error) {
	var out Page[EmployeeDebugTask]
	if !ValidID(w) || !ValidID(actor) || !ValidID(agent) {
		return out, Fail("invalid_argument", 400, "工作区或员工 ID 无效")
	}
	n, err := pageLimit(limit)
	if err != nil {
		return out, err
	}
	scope := "employee-debug:" + w + ":" + actor + ":" + agent
	var before time.Time
	id := ""
	if raw != "" {
		c, e := s.decodeCursor(raw, scope)
		if e != nil || !ValidID(c.ID) || c.Time.IsZero() {
			return out, Fail("invalid_cursor", 400, "测试任务游标无效")
		}
		before, id = c.Time, c.ID
	}
	st, ok := s.Store.(debugStore)
	if !ok {
		return out, Fail("dependency_unavailable", 503, "员工调试暂不可用")
	}
	items, err := st.EmployeeDebugTasks(ctx, w, actor, agent, before, id, n+1)
	if err != nil {
		return out, err
	}
	if len(items) > n {
		items = items[:n]
		last := items[n-1]
		next, e := s.encodeCursor(cursor{Scope: scope, ID: last.ID, Time: last.CreatedAt})
		if e != nil {
			return out, e
		}
		out.NextCursor = &next
	}
	out.Items = items
	return out, nil
}
