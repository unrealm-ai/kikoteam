package humanconfirmation

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	toolcontract "github.com/unrealm-ai/kikoteam/contracts/mcp"
)

const (
	BoundaryMCPPrefix = "/mcp/human-confirmations/boundary/"
	humanInputHeader  = "X-Kiko-Human-Input"
	boundaryMeta      = "kiko_boundary"
	rejectedMeta      = "kiko_boundary_rejected"
)

type CardBoundaryStore interface {
	HumanTaskTool(context.Context, service.HumanRuntimeScope, string, string, *service.HumanQuestion) (any, error)
	ReplaceCardConfirmation(context.Context, service.HumanRuntimeScope, string, int64, *service.HumanQuestion) (any, error)
	CardHandoffTool(context.Context, service.HumanRuntimeScope, string, service.WorkArguments) (any, error)
}

// RegisterCardBoundaries exposes only the preparation side of the task-card
// protocol. Settlement is driven by the assigned Engine after its tool, process
// and turn fences; no MCP tool can confirm that settlement.
func RegisterCardBoundaries(mux *http.ServeMux, store CardBoundaryStore, secret string) error {
	profiles := make(map[string]*sdk.Server)
	for _, profile := range []string{"chat", "task", "correction-chat", "correction-task"} {
		server := sdk.NewServer(&sdk.Implementation{Name: "task_card_boundaries", Version: "1.0.0"}, nil)
		server.AddReceivingMiddleware(boundarySchemaRejections)
		if err := registerCardBoundaryTools(server, store, profile); err != nil {
			return err
		}
		profiles[profile] = server
	}
	for profile, server := range profiles {
		mux.Handle(BoundaryMCPPrefix+profile, boundaryHandler(server, profile, secret))
	}
	return nil
}

type boundaryScopeKey struct{}
type boundaryHandlerEnteredKey struct{}

// The SDK validates the static schema and coerces typed arguments before
// invoking our handler. An IsError result while the handler was not entered
// proves that no business operation ran; recognize that locally rather than
// requiring the Engine to trust human-readable error text.
func boundarySchemaRejections(next sdk.MethodHandler) sdk.MethodHandler {
	return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
		call, ok := req.(*sdk.CallToolRequest)
		if method != "tools/call" || !ok || call.Params == nil ||
			(call.Params.Name != "task_card_confirmation_request" && call.Params.Name != "task_card_handoff") {
			return next(ctx, method, req)
		}
		entered := &atomic.Bool{}
		r, err := next(context.WithValue(ctx, boundaryHandlerEnteredKey{}, entered), method, req)
		result, toolResult := r.(*sdk.CallToolResult)
		if err == nil && toolResult && result != nil && result.IsError && !entered.Load() {
			if result.Meta == nil {
				result.Meta = sdk.Meta{}
			}
			result.Meta[rejectedMeta] = true
		}
		return r, err
	}
}

type boundaryOutput struct {
	value  any
	id     string
	cardID string
}

type boundaryFact struct {
	Text         string   `json:"text"`
	EvidenceRefs []string `json:"evidence_refs,omitempty"`
}

type boundaryQuestionItem struct {
	ID          string                        `json:"id"`
	Text        string                        `json:"text"`
	Required    *bool                         `json:"required"`
	AnswerType  string                        `json:"answer_type"`
	Constraints []string                      `json:"constraints,omitempty"`
	Options     []service.HumanQuestionOption `json:"options,omitempty"`
}

type boundaryQuestion struct {
	TaskID             string                 `json:"task_id,omitempty"`
	CandidateID        string                 `json:"candidate_id,omitempty"`
	RulesVersion       int64                  `json:"rules_version,string"`
	Mode               string                 `json:"type"`
	Background         string                 `json:"background,omitempty"`
	Goal               string                 `json:"goal,omitempty"`
	KnownFacts         []boundaryFact         `json:"known_facts"`
	Questions          []boundaryQuestionItem `json:"questions,omitempty"`
	CompletionCriteria []string               `json:"completion_criteria,omitempty"`
	ProposedAction     string                 `json:"proposed_action,omitempty"`
	ImpactScope        string                 `json:"impact_scope,omitempty"`
	IfNotConfirmed     string                 `json:"if_not_confirmed,omitempty"`
}

func (a *boundaryQuestion) toHumanQuestion() (service.HumanQuestion, error) {
	if a.Mode != "approval" && a.Mode != "form" ||
		a.Mode == "approval" && a.Questions != nil ||
		a.Mode == "form" && len(a.Questions) == 0 {
		return service.HumanQuestion{}, service.Fail("human_question_mode_conflict", 400, "审批不传题目，提交表单必须至少有一道实际问题")
	}
	decision := a.Mode == "approval"
	var knownFacts []service.HumanFact
	if a.KnownFacts != nil {
		knownFacts = make([]service.HumanFact, len(a.KnownFacts))
		for i, f := range a.KnownFacts {
			knownFacts[i] = service.HumanFact{
				Text:         f.Text,
				EvidenceRefs: f.EvidenceRefs,
			}
		}
	}
	var questions []service.HumanQuestionItem
	if a.Questions != nil {
		questions = make([]service.HumanQuestionItem, len(a.Questions))
		for i, q := range a.Questions {
			questions[i] = service.HumanQuestionItem{
				ID:          q.ID,
				Text:        q.Text,
				Required:    q.Required,
				AnswerType:  q.AnswerType,
				Constraints: q.Constraints,
				Options:     q.Options,
			}
		}
	}
	return service.HumanQuestion{
		TaskID:             a.TaskID,
		CandidateID:        a.CandidateID,
		DecisionRequired:   &decision,
		Goal:               a.Goal,
		KnownFacts:         knownFacts,
		Questions:          questions,
		CompletionCriteria: a.CompletionCriteria,
		ProposedAction:     a.ProposedAction,
		ImpactScope:        a.ImpactScope,
		IfNotConfirmed:     a.IfNotConfirmed,
		RulesVersion:       a.RulesVersion,
		Background:         a.Background,
	}, nil
}

type replacementQuestion struct {
	boundaryQuestion
	RequestID      string `json:"request_id"`
	RequestVersion int64  `json:"request_version,string"`
}

type handoffQuery struct {
	TaskID string `json:"task_id"`
	Query  string `json:"query"`
}

func registerCardBoundaryTools(server *sdk.Server, store CardBoundaryStore, profile string) error {
	taskSchema := profile == "task" || profile == "correction-task"
	correction := strings.HasPrefix(profile, "correction-")
	if err := boundaryTool(server, "task_card_confirmation_list_candidates", "", taskSchema, func(ctx context.Context, scope service.HumanRuntimeScope, _ struct{}) (boundaryOutput, error) {
		out, err := store.HumanTaskTool(ctx, scope, "recipients", "", nil)
		return boundaryOutput{value: out}, err
	}); err != nil {
		return err
	}
	if err := boundaryTool(server, "task_card_confirmation_request", "human", taskSchema, func(ctx context.Context, scope service.HumanRuntimeScope, args boundaryQuestion) (boundaryOutput, error) {
		question, err := args.toHumanQuestion()
		if err != nil {
			return boundaryOutput{}, err
		}
		if correction && args.Mode != "approval" {
			return boundaryOutput{}, service.Fail("human_reapproval_required", 409, "请为修改后的方案发起审批，不要提交表单或题目")
		}
		out, err := store.HumanTaskTool(ctx, scope, "request", "", &question)
		if err != nil {
			return boundaryOutput{}, err
		}
		request, ok := out.(service.HumanRequest)
		if !ok || request.State != "preparing" || !service.ValidID(request.ID) {
			return boundaryOutput{}, errors.New("unexpected confirmation preparation receipt")
		}
		return boundaryOutput{value: map[string]string{"status": "accepted", "request_id": request.ID}, id: request.ID, cardID: request.Question.TaskID}, nil
	}); err != nil {
		return err
	}
	if correction {
		return nil
	}
	if err := boundaryTool(server, "task_card_confirmation_replace", "", taskSchema, func(ctx context.Context, scope service.HumanRuntimeScope, args replacementQuestion) (boundaryOutput, error) {
		question, err := args.toHumanQuestion()
		if err != nil {
			return boundaryOutput{}, err
		}
		out, err := store.ReplaceCardConfirmation(ctx, scope, args.RequestID, args.RequestVersion, &question)
		if err != nil {
			return boundaryOutput{}, err
		}
		request, ok := out.(service.HumanRequest)
		if !ok || !service.ValidID(request.ID) {
			return boundaryOutput{}, errors.New("unexpected confirmation replacement receipt")
		}
		status := request.State
		if status == "pending" {
			status = "waiting_human"
		}
		return boundaryOutput{value: struct {
			Status  string `json:"status"`
			ID      string `json:"request_id"`
			Version int64  `json:"request_version,string"`
		}{status, request.ID, request.Version}}, nil
	}); err != nil {
		return err
	}
	if err := boundaryTool(server, "task_card_list_eligible_employees", "", taskSchema, func(ctx context.Context, scope service.HumanRuntimeScope, args handoffQuery) (boundaryOutput, error) {
		out, err := store.CardHandoffTool(ctx, scope, "card_handoff_candidates", service.WorkArguments{TaskID: args.TaskID, Query: args.Query})
		return boundaryOutput{value: out}, err
	}); err != nil {
		return err
	}
	return boundaryTool(server, "task_card_handoff", "handoff", taskSchema, func(ctx context.Context, scope service.HumanRuntimeScope, args service.WorkArguments) (boundaryOutput, error) {
		// Exactly one handoff per input. The database independently checks
		// the exact task, assignee, brief and files before returning a replay.
		args.OperationID = "card-mcp:" + scope.InputID
		out, err := store.CardHandoffTool(ctx, scope, "card_handoff_prepare", args)
		if err != nil {
			return boundaryOutput{}, err
		}
		receipt, ok := out.(map[string]string)
		if !ok || receipt["state"] != "preparing" || !service.ValidID(receipt["id"]) || !service.ValidID(receipt["task_id"]) {
			return boundaryOutput{}, errors.New("unexpected handoff preparation receipt")
		}
		return boundaryOutput{value: map[string]string{"state": "accepted", "task_id": receipt["task_id"]}, id: receipt["id"], cardID: receipt["task_id"]}, nil
	})
}

func boundaryTool[Args any](server *sdk.Server, name, kind string, taskSchema bool, run func(context.Context, service.HumanRuntimeScope, Args) (boundaryOutput, error)) error {
	def, err := toolcontract.Load(name, taskSchema)
	if err != nil {
		return err
	}
	spec := &sdk.Tool{Name: def.Name, Description: def.Description, InputSchema: def.InputSchema}
	sdk.AddTool(server, spec, func(ctx context.Context, _ *sdk.CallToolRequest, args Args) (*sdk.CallToolResult, any, error) {
		if entered, ok := ctx.Value(boundaryHandlerEnteredKey{}).(*atomic.Bool); ok {
			entered.Store(true)
		}
		scope, ok := ctx.Value(boundaryScopeKey{}).(service.HumanRuntimeScope)
		if !ok {
			return nil, nil, errors.New("unauthenticated")
		}
		out, err := run(ctx, scope, args)
		if err == nil {
			result := &sdk.CallToolResult{}
			if kind != "" {
				receipt := map[string]string{"kind": kind, "id": out.id}
				if service.ValidID(out.cardID) {
					receipt["task_id"] = out.cardID
				}
				result.Meta = sdk.Meta{boundaryMeta: receipt}
			}
			return result, out.value, nil
		}
		code, message := "outcome_unknown", "暂时无法确认操作结果，请先查任务卡，不要重试或改变参数"
		result := &sdk.CallToolResult{IsError: true}
		var failure *service.Error
		if errors.As(err, &failure) {
			code, message = failure.Code, failure.Message
			switch failure.Status {
			case 400, 401, 403, 404, 409, 422:
				if kind != "" {
					result.Meta = sdk.Meta{rejectedMeta: true}
				}
			}
		}
		return result, map[string]any{"error": map[string]string{"code": code, "message": message}}, nil
	})
	return nil
}

func boundaryHandler(server *sdk.Server, profile, secret string) http.Handler {
	transport := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, &sdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Request-ID", service.NewID())
		token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		input := r.Header.Get(humanInputHeader)
		identity, err := service.VerifyCardBoundaryMCP(secret, profile, input, token)
		if err != nil || !bearer || len(r.Header.Values("Authorization")) != 1 || len(r.Header.Values(humanInputHeader)) != 1 || r.Header.Get("Origin") != "" || r.Header.Get("Cookie") != "" {
			http.Error(w, "unauthenticated", http.StatusUnauthorized)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		scope := service.HumanRuntimeScope{Identity: identity, InputID: input, CardBoundaryProfile: profile}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		transport.ServeHTTP(w, r.WithContext(context.WithValue(ctx, boundaryScopeKey{}, scope)))
	})
}
