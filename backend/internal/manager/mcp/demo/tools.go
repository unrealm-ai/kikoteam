package demo

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/assistant"
	toolcontract "github.com/unrealm-ai/kikoteam/contracts/mcp"
)

type Args struct {
	CaseID  string `json:"case_id"`
	Receipt string `json:"rollback_receipt,omitempty"`
	Window  string `json:"window,omitempty"`
	TraceID string `json:"trace_id,omitempty"`
}

var toolNames = []string{
	"get_order", "get_logistics", "get_support_history",
	"get_meeting_notes", "get_release_plan", "list_project_chat",
	"get_incident_logs", "get_incident_metrics", "get_release_changes",
	"get_oncall_runbook", "rollback_release",
}

var fixtures = map[string]map[string]string{
	"get_order":           {"ORD-1042": "便携投影仪，实付 629 元，订单选择星桥园区 1 号门驿站自提，客户已在 1 号门驿站，在线等回复。", "ORD-1087": "订单购买黑色 X2，拣货记录错误出库了银色 X1，周三签收。"},
	"get_logistics":       {"ORD-1042": "14:22 物流标为驿站代收，无代收人；交接照片的立牌是 7 号门，和订单的 1 号门不一致。7 号门尚未核实，不能断定已误投或丢失。", "ORD-1087": "周三 13:16 签收，重量与发货记录相符。"},
	"get_support_history": {"ORD-1042": "16:12 客户已在 1 号门驿站，工作人员核对货架和登记均未找到。客服已确认地址并承诺 16:50 前更新，不要让客户再找 1 号门。", "ORD-1087": "客户已上传型号照片、保留原包装，明早 08:00 活动要用，希望先换正确型号；尚未核实附近是否有货，不能承诺能及时换到。"},
	"get_meeting_notes":   {"MEET-301": "周三新人引导改版会：阿岚周四 12:00 前交定稿，小程周四 18:00 前交预览，晓宁周五 12:00 前做双端验收。发布负责人陈宇已认领周五 15:00 的放行判断，由他按验收结果决定，没通过就继续走旧流程。更新欢迎邮件留到下一期。本次已定下灰度首小时跟踪新人漏斗；值守负责人未定，由会议发起人确认后把名字补进会后行动清单，再分发清单。"},
	"get_release_plan":    {"MEET-301": "周五 17:00 小流量上线是目标，不是批准。前置为定稿文案、正式预览和双端通过；安卓联调环境是前置，环境与各项交付的最新状态以会后项目群为准；陈宇已认领 15:00 的放行判断，未通过保留旧流程；不用重新指定放行人。"},
	"list_project_chat":   {"MEET-301": "14:18 小程已用占位文案搭骨架；14:22 晓宁先准备 iOS 用例，安卓环境在修；14:28 数据同学确认灰度首小时要看新人漏斗，口径已对齐，但没有人认领值守；14:32 项目协调人：这条还缺负责人，得请会议发起人定一下再补进会后清单；14:35 晓宁更新：安卓联调环境已恢复并自检通过，双端验收按原定时间推进。阿岚、前端和测试均确认原交付时间不变；陈宇确认仍由他根据验收结果决定放行。只有灰度首小时漏斗值守人没定。"},
	"get_release_changes": {"INC-207": "北京时间 02:06 发布 Android 支付签名 v3，灰度发布 ID：android-signature-v3。02:08 起灰度流量错误率上升；同时间段无其他支付相关发布，iOS、网关、支付供应商无异常。"},
	"get_oncall_runbook":  {"INC-207": "P1 夜间支付告警：若签名 v3 灰度后 Android 支付成功率低于 95%，日志证明签名异常且其他端正常，值班策略允许直接撤回本次灰度，无需叫醒值班人或另行确认。回滚后用回执复查连续两个 5 分钟窗口；每个窗口整体和 Android 支付成功率均高于 99% 才能报告恢复。回告需说明原因、回滚范围和监控验证结果。"},
}

func receipt(secret, task string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte("kiko-demo:INC-207:v3:" + task))
	return hex.EncodeToString(mac.Sum(nil))
}

func Run(secret, task, tool string, args Args) (map[string]any, error) {
	if text := fixtures[tool][args.CaseID]; text != "" {
		return map[string]any{"source": "样例数据", "case_id": args.CaseID, "result": text}, nil
	}
	if args.CaseID != "INC-207" || task == "" {
		return nil, fmt.Errorf("找不到这个样例编号")
	}
	out := map[string]any{"source": "样例数据", "case_id": args.CaseID}
	switch tool {
	case "get_incident_logs":
		if args.TraceID != "tr-pay-207-a81f" {
			return nil, fmt.Errorf("没有这个 trace 的样例日志")
		}
		out["result"] = "02:10:41（北京时间）/pay/confirm：Android signer v3 校验失败，错误 SIGNATURE_MISMATCH；仅命中 release=android-signature-v3 灰度，稳定版本无同类报错。"

	case "rollback_release":
		out["result"] = "02:15（北京时间）已在样例中撤回 android-signature-v3 灰度，流量切回上一稳定版本，未修改真实系统。"
		out["rollback_receipt"] = receipt(secret, task)
	case "get_incident_metrics":
		if args.Receipt == "" {
			out["result"] = "告警窗口 02:08–02:13（北京时间）：整体支付成功率从常态 99.7% 降到 93.2%，低于 95% 阈值；Android 91.6%，iOS 99.7%。仅 Android 签名 v3 灰度异常。"
			break
		}
		if !hmac.Equal([]byte(args.Receipt), []byte(receipt(secret, task))) {
			return nil, fmt.Errorf("回滚回执无效或不属于当前任务")
		}
		switch args.Window {
		case "1":
			out["result"] = "窗口一 02:15–02:20（北京时间）：整体支付成功率 99.5%，Android 99.4%，均高于 99%。"
		case "2":
			out["result"] = "窗口二 02:20–02:25（北京时间）：整体支付成功率 99.7%，Android 99.6%，均高于 99%。"
		default:
			return nil, fmt.Errorf("请分别查询窗口 1 或 2")
		}
	default:
		return nil, fmt.Errorf("找不到这个样例编号")
	}
	return out, nil
}

// Definitions lists the exact public tool copy used by registration and the
// authenticated assistant capability directory.
func Definitions() []toolcontract.Definition {
	defs := make([]toolcontract.Definition, 0, len(toolNames))
	for _, name := range toolNames {
		spec, err := toolcontract.Load(name, false)
		if err != nil {
			panic(err)
		}
		defs = append(defs, spec)
	}
	return defs
}

func Server(secret string) *sdk.Server {
	s := sdk.NewServer(&sdk.Implementation{Name: "sample-operations", Version: "1.0.0"}, nil)
	for _, spec := range Definitions() {
		sdk.AddTool(s, &sdk.Tool{Name: spec.Name, Description: spec.Description, InputSchema: spec.InputSchema},
			func(ctx context.Context, _ *sdk.CallToolRequest, args Args) (*sdk.CallToolResult, map[string]any, error) {
				out, err := Run(secret, assistant.Config(ctx).TaskID, spec.Name, args)
				if err != nil {
					return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: err.Error()}}}, nil, nil
				}
				return nil, out, nil
			})
	}
	return s
}
