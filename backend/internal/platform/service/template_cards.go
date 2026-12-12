package service

import (
	"slices"
	"strings"
)

// TemplateParamCopy holds localized display copy for a built-in template parameter.
type TemplateParamCopy struct {
	Label       string   `json:"label,omitempty"`
	Description string   `json:"description,omitempty"`
	Default     any      `json:"default,omitempty"`
	Options     []string `json:"options,omitempty"`
}

// TemplatePackageCopy holds localized display copy for a built-in capability package.
type TemplatePackageCopy struct {
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
}

// TemplateExampleCopy holds localized display copy for a built-in template example task.
type TemplateExampleCopy struct {
	Title  string `json:"title,omitempty"`
	Text   string `json:"text,omitempty"`
	Output string `json:"output,omitempty"`
}

// TemplateLocaleCopy holds localized release-owned display metadata for a built-in agent template.
type TemplateLocaleCopy struct {
	Name              string                         `json:"name"`
	Role              string                         `json:"role"`
	Tags              []string                       `json:"tags,omitempty"`
	Audience          string                         `json:"audience,omitempty"`
	Deliverables      string                         `json:"deliverables,omitempty"`
	ModelRequirements string                         `json:"model_requirements,omitempty"`
	Instruction       string                         `json:"instruction_template,omitempty"`
	Parameters        map[string]TemplateParamCopy   `json:"parameters,omitempty"`
	Packages          map[string]TemplatePackageCopy `json:"packages,omitempty"`
	Examples          map[string]TemplateExampleCopy `json:"examples,omitempty"`
}

// TemplateCard is release-owned localized display copy. It is independent of immutable template versions.
type TemplateCard struct {
	Locales map[string]TemplateLocaleCopy `json:"locales"`
}

var templateCardCopy = map[string]*TemplateCard{
	"business-analyst": {
		Locales: map[string]TemplateLocaleCopy{
			"en": {
				Name:              "Business Data Analyst",
				Role:              "Consolidate Excel workbooks, validate formulas, reconcile collections, and prepare editable business briefings.",
				Tags:              []string{"Data Analysis", "Scheduled Patrol", "Ready to Use", "Excel & PPT"},
				Audience:          "Operations leads, sales operations",
				Deliverables:      "SKU breakdown, metric summary, morning standup takeaways",
				ModelRequirements: "Requires an enabled, verified model. You can try it right away with the sample input.",
				Instruction:       "First check units, quantities, unit prices, and missing records. Calculate using {{preference}}; recompute totals from line items, and identify the top product by unit volume and by revenue separately. Note assumptions and anomalies, and do not extrapolate trends from a single period. Prefer existing attachments, authorized data, and default definitions. Complete the task directly when sufficient information is available, and mark missing fields as unknown.",
				Parameters: map[string]TemplateParamCopy{
					"preference": {
						Label:   "Calculation Basis",
						Default: "by product revenue, rounded to two decimal places",
					},
				},
				Packages: map[string]TemplatePackageCopy{
					"core": {
						Name:        "Core Delivery",
						Description: "Consolidate Excel workbooks, validate formulas, reconcile collections, and prepare editable business briefings.",
					},
				},
				Examples: map[string]TemplateExampleCopy{
					"first_task": {
						Title:  "First Try",
						Text:   "Product A sold 12 units at $99 each; Product B sold 8 units at $149 each; Product C sold 5 units at $199 each. Please prepare a morning standup sales brief.",
						Output: "A: $1,188, B: $1,192, C: $995. Total: 25 units, $3,375. Product A leads in unit volume, while Product B leads Product A in revenue by $4.",
					},
				},
			},
		},
	},
	"meeting-coordinator": {
		Locales: map[string]TemplateLocaleCopy{
			"en": {
				Name:              "Meeting Follow-up Coordinator",
				Role:              "Extract decisions, due dates, and owners from meeting notes and to-dos, with links to original sources.",
				Tags:              []string{"Workflow & Tracking", "Knowledge Base", "Ready to Use", "IM & Docs"},
				Audience:          "Project managers, team leads",
				Deliverables:      "Decisions, action item tracker, unassigned items",
				ModelRequirements: "Requires an enabled, verified model. You can try it right away with the sample input.",
				Instruction:       "Distinguish decisions, suggestions, and commitments, formatted {{preference}}. For each action item, keep the owner, due date, prerequisites, and source reference. Mark missing fields as TBD. When updates arrive, modify only the affected items. Prefer existing attachments, authorized data, and default definitions. Complete the task directly when sufficient information is available, and mark missing fields as unknown.",
				Parameters: map[string]TemplateParamCopy{
					"preference": {
						Label:   "Report Format",
						Default: "grouped by owner",
					},
				},
				Packages: map[string]TemplatePackageCopy{
					"core": {
						Name:        "Core Delivery",
						Description: "Extract decisions, due dates, and owners from meeting notes and to-dos, with links to original sources.",
					},
					"feishu": {
						Name:        "Feishu Docs",
						Description: "Uses app credentials or user authorization for read-only search and retrieval of authorized Feishu documents.",
					},
					"tencent_meeting": {
						Name:        "Tencent Meeting Minutes",
						Description: "Uses a personal Tencent Meeting token to look up completed meetings, recordings, and AI minutes.",
					},
					"dingtalk": {
						Name:        "DingTalk To-Dos",
						Description: "Connects via a dedicated DingTalk MCP Marketplace service URL to query to-dos by criteria.",
					},
				},
				Examples: map[string]TemplateExampleCopy{
					"first_task": {
						Title:  "First Try",
						Text:   "The pilot is set for Tuesday. Alex will send the quote on Friday, and Sam will schedule the launch after receiving it. Customer training was also mentioned. Organize a post-meeting follow-up sheet.",
						Output: "Decision: Pilot on Tuesday. Alex | Deliver quote on Friday. Sam | Schedule launch after quote arrives, date TBD. Customer training | Owner unassigned, date TBD.",
					},
					"try_feishu": {
						Title:  "Feishu Docs",
						Text:   "Summarize the finalized decisions from our Feishu project docs with links to the original passages.",
						Output: "Extract decisions, due dates, and owners from meeting notes and to-dos, with links to original sources.",
					},
					"try_tencent_meeting": {
						Title:  "Tencent Meeting Minutes",
						Text:   "Compile action items and owners from recently completed meetings.",
						Output: "Extract decisions, due dates, and owners from meeting notes and to-dos, with links to original sources.",
					},
					"try_dingtalk": {
						Title:  "DingTalk To-Dos",
						Text:   "List to-dos due today and overdue items, grouped by owner.",
						Output: "Extract decisions, due dates, and owners from meeting notes and to-dos, with links to original sources.",
					},
				},
			},
		},
	},
	"customer-followup": {
		Locales: map[string]TemplateLocaleCopy{
			"en": {
				Name:              "Customer Follow-up Assistant",
				Role:              "Compile follow-up briefs, stalled opportunities, and customer visit routes from existing records.",
				Tags:              []string{"Workflow & Tracking", "Human Approval", "Ready to Use", "CRM & Maps"},
				Audience:          "Sales and customer success teams",
				Deliverables:      "Customer follow-up card, message draft, open questions to verify",
				ModelRequirements: "Requires an enabled, verified model. You can try it right away with the sample input.",
				Instruction:       "Draft messages with a {{preference}} tone. Separate explicit customer requirements, unverified assumptions, and next steps. Do not promise features, pricing, or launch dates that are not confirmed in the source material. Hand off all drafts for user confirmation before sending. Prefer existing attachments, authorized data, and default definitions. Complete the task directly when sufficient information is available, and mark missing fields as unknown.",
				Parameters: map[string]TemplateParamCopy{
					"preference": {
						Label:   "Tone of Voice",
						Default: "concise and professional",
					},
				},
				Packages: map[string]TemplatePackageCopy{
					"core": {
						Name:        "Core Delivery",
						Description: "Compile follow-up briefs, stalled opportunities, and customer visit routes from existing records.",
					},
					"fxiaoke": {
						Name:        "Fxiaoke CRM",
						Description: "Uses your organization's MCP endpoint and authorization for read-only queries on accounts, opportunities, and follow-up logs.",
					},
					"amap": {
						Name:        "Amap",
						Description: "Enter an Amap Web Service API key to look up store locations, distances, and visit routes.",
					},
				},
				Examples: map[string]TemplateExampleCopy{
					"first_task": {
						Title:  "First Try",
						Text:   "The customer wants a 5-seat pilot first, cares most about permission isolation, and expects budget approval next month. Draft a follow-up message and two questions for our next call.",
						Output: "Draft: Recommend scheduling a permission-isolation walkthrough first, then finalizing the 5-seat pilot scope. Questions to ask: Which role boundaries need verification during the pilot? What date is next month's budget review?",
					},
					"try_fxiaoke": {
						Title:  "Fxiaoke CRM",
						Text:   "List opportunities with no follow-up activity in the past two weeks, along with the last contact timestamp.",
						Output: "Compile follow-up briefs, stalled opportunities, and customer visit routes from existing records.",
					},
					"try_amap": {
						Title:  "Amap",
						Text:   "Calculate the driving distance from Shanghai Hongqiao Railway Station to Shanghai International Convention Center, with a route overview.",
						Output: "Compile follow-up briefs, stalled opportunities, and customer visit routes from existing records.",
					},
				},
			},
		},
	},
	"content-editor": {
		Locales: map[string]TemplateLocaleCopy{
			"en": {
				Name:              "Content Operations Editor",
				Role:              "Turn public sources into competitor comparisons and drafts for WeChat Official Accounts, WeCom, and email, and edit short videos from uploaded assets.",
				Tags:              []string{"Copywriting", "Multi-Channel", "Web & Market Data", "Image & Video AI"},
				Audience:          "Operations, product marketing",
				Deliverables:      "Group announcement, article intro, demo talking points, edited video",
				ModelRequirements: "Requires an enabled, verified model. You can try it right away with the sample input.",
				Instruction:       "Write in a {{preference}} style, using only facts confirmed in the input. Tailor the angle for each channel and verify word count, call to action, and terminology. When revising from feedback, edit only the requested version. Prefer existing attachments, authorized data, and default definitions. Complete the task directly when sufficient information is available, and mark missing fields as unknown.",
				Parameters: map[string]TemplateParamCopy{
					"preference": {
						Label:   "Brand Voice",
						Default: "clear and restrained",
					},
				},
				Packages: map[string]TemplatePackageCopy{
					"core": {
						Name:        "Core Delivery",
						Description: "Organize competitor research and multi-channel copy, trim video clips, and combine images and audio into MP4 exports.",
					},
					"exa": {
						Name:        "Exa Web Search",
						Description: "Searches public web pages with source links; anonymous access is subject to provider rate limits.",
					},
					"zhipu": {
						Name:        "Zhipu Web Search",
						Description: "Uses a GLM Coding Plan API key enabled for web-search MCP access.",
					},
				},
				Examples: map[string]TemplateExampleCopy{
					"first_task": {
						Title:  "First Try",
						Text:   "We just launched task result reports and execution trace views. Write a customer group announcement under 40 words, an article opening paragraph, and three short demo talking points.",
						Output: "Announcement: Once a task finishes, check the summary back in the original thread and click \"View Task\" to inspect every step.\nArticle intro: Ever wonder how far along your AI employee is on a delegated task? You can now track progress straight from the original conversation.\nDemo: Delegate the task. Review the summary in chat. Open the task to inspect the full trace.",
					},
					"try_exa": {
						Title:  "Exa Web Search",
						Text:   "Research enterprise edition features of major collaborative workspace tools in China and provide verifiable public sources.",
						Output: "Turn public sources into competitor comparisons and drafts for WeChat Official Accounts, WeCom, and email.",
					},
					"try_zhipu": {
						Title:  "Zhipu Web Search",
						Text:   "Search recent enterprise digital workplace announcements and compile three source-backed briefs.",
						Output: "Turn public sources into competitor comparisons and drafts for WeChat Official Accounts, WeCom, and email.",
					},
				},
			},
		},
	},
	"feedback-analyst": {
		Locales: map[string]TemplateLocaleCopy{
			"en": {
				Name:              "User Feedback Analyst",
				Role:              "Synthesize recurring issues from support logs and existing materials, and write FAQs for resolved cases.",
				Tags:              []string{"Research & Intel", "Knowledge Base", "Ready to Use", "IM & Docs"},
				Audience:          "Product managers, user research teams",
				Deliverables:      "Feedback evidence table, issue clusters, interview guide",
				ModelRequirements: "Requires an enabled, verified model. You can try it right away with the sample input.",
				Instruction:       "Group feedback using {{preference}}, preserving verbatim quotes, sources, and sample sizes. List duplicate submissions from the same user separately without inflating counts. Separate observations from hypotheses, and propose verifiable questions for the next research round. Prefer existing attachments, authorized data, and default definitions. Complete the task directly when sufficient information is available, and mark missing fields as unknown.",
				Parameters: map[string]TemplateParamCopy{
					"preference": {
						Label:   "Analysis Lens",
						Default: "prioritize issues that block task completion",
					},
				},
				Packages: map[string]TemplatePackageCopy{
					"core": {
						Name:        "Core Delivery",
						Description: "Synthesize recurring issues from support logs and existing materials, and write FAQs for resolved cases.",
					},
					"feishu": {
						Name:        "Feishu Docs",
						Description: "Uses app credentials or user authorization for read-only search and retrieval of authorized Feishu documents.",
					},
				},
				Examples: map[string]TemplateExampleCopy{
					"first_task": {
						Title:  "First Try",
						Text:   "Three users said: \"I can't find the task result,\" \"I don't know if the task finished,\" and \"I'd like to export a spreadsheet.\" Cluster these and propose a follow-up interview question.",
						Output: "2 users cited task visibility (1 looking for results, 1 checking completion status). 1 user requested exports. Priority follow-up: After delegating a task, where do you look to tell whether it has finished?",
					},
					"try_feishu": {
						Title:  "Feishu Docs",
						Text:   "Summarize recent user feedback from authorized project docs, citing the source for each theme.",
						Output: "Synthesize recurring issues from support logs and existing materials, and write FAQs for resolved cases.",
					},
				},
			},
		},
	},
	"release-assistant": {
		Locales: map[string]TemplateLocaleCopy{
			"en": {
				Name:              "Release Delivery Assistant",
				Role:              "Produce PR reviews, risk checklists, and weekly release reports from changelogs and test results.",
				Tags:              []string{"Coding & Dev", "Workflow & Tracking", "Scheduled Patrol", "Git & Code"},
				Audience:          "Engineering leads, QA, delivery managers",
				Deliverables:      "Change summary, test coverage matrix, handoff checklist",
				ModelRequirements: "Requires an enabled, verified model. You can try it right away with the sample input.",
				Instruction:       "Organize user-visible changes, covered scenarios, risks, and owners with {{preference}}. Every pass verdict must reference an explicit test record. Distinguish missing evidence from failed tests, and list the minimal follow-up verification steps when records are incomplete. Prefer existing attachments, authorized data, and default definitions. Complete the task directly when sufficient information is available, and mark missing fields as unknown.",
				Parameters: map[string]TemplateParamCopy{
					"preference": {
						Label:   "Handoff Format",
						Default: "unverified items pinned at top",
					},
				},
				Packages: map[string]TemplatePackageCopy{
					"core": {
						Name:        "Core Delivery",
						Description: "Produce PR reviews, risk checklists, and weekly release reports from changelogs and test results.",
					},
					"github": {
						Name:        "GitHub",
						Description: "Connect with a personal access token (PAT) or GitHub OAuth to read pull requests, issues, and commits in authorized repositories. With write permission, create issues, add comments, open pull requests, and push to work branches.",
					},
				},
				Examples: map[string]TemplateExampleCopy{
					"first_task": {
						Title:  "First Try",
						Text:   "This release updates login timeout and report export. Login regression passed; export was only tested with an empty table, not a large dataset. Prepare a release handoff.",
						Output: "Pending verification: Large-table export — run a test with a typical high-volume dataset and verify row counts. Login timeout regression passed. Empty-table export has a test record; result pending confirmation.",
					},
					"try_github": {
						Title:  "GitHub",
						Text:   "Query PRs merged this week in the target repository, summarize user-visible changes, and include links.",
						Output: "Produce PR reviews, risk checklists, and weekly release reports from changelogs and test results.",
					},
				},
			},
		},
	},
	"market-reporter": {
		Locales: map[string]TemplateLocaleCopy{
			"en": {
				Name:              "Market Brief Reporter",
				Role:              "Compile latest trading-day briefs for stock indices and watchlists using verified market quotes.",
				Tags:              []string{"Research & Intel", "Scheduled Patrol", "Ready to Use", "Web & Market Data"},
				Audience:          "Market research, executive management",
				Deliverables:      "Index and stock briefs with trading dates, timestamps, and sources",
				ModelRequirements: "Requires available chat and background task models.",
				Instruction:       "Autonomously delegate background market-data checks and deliver verified results back to the original conversation. Cite only data returned by tools in this run. Prefer existing attachments, authorized data, and default definitions. Complete the task directly when sufficient information is available, and mark missing fields as unknown.",
				Packages: map[string]TemplatePackageCopy{
					"core": {
						Name:        "Core Delivery",
						Description: "Compile latest trading-day briefs for stock indices and watchlists using verified market quotes.",
					},
					"stock": {
						Name:        "A-Share Quick Quotes",
						Description: "Public community feed providing the three major mainland China stock indices and stock snapshots. No auth required; includes upstream timestamps.",
					},
					"hithink": {
						Name:        "iFinD (Hithink) A-Share Market",
						Description: "Workspace provides a Hithink API key to query A-share spot prices, historical quotes, and financial indicators.",
					},
				},
				Examples: map[string]TemplateExampleCopy{
					"try_stock": {
						Title:  "A-Share Quick Quotes",
						Text:   "Check the levels, daily change percentages, and quote timestamps for the three major mainland China indices on the latest trading day, and post the brief here.",
						Output: "Compile latest trading-day briefs for stock indices and watchlists using verified market quotes.",
					},
					"try_hithink": {
						Title:  "iFinD (Hithink) A-Share Market",
						Text:   "Use Hithink to summarize Kweichow Moutai's price movement over the last five trading days with exact trading dates.",
						Output: "Compile latest trading-day briefs for stock indices and watchlists using verified market quotes.",
					},
				},
			},
		},
	},
}

// BuiltinTemplateCard returns release-owned localized display copy for a built-in template key, or nil if unknown.
func BuiltinTemplateCard(key string) *TemplateCard {
	if key == "" {
		return nil
	}
	return templateCardCopy[key]
}

// MatchingTemplateKeys returns built-in template keys whose localized display metadata matches query case-insensitively.
func MatchingTemplateKeys(query string) []string {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return nil
	}
	term := strings.ToLower(trimmed)
	var keys []string
	for key, card := range templateCardCopy {
		if templateCardMatches(card, term) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}

func templateCardMatches(card *TemplateCard, term string) bool {
	if card == nil {
		return false
	}
	for _, copy := range card.Locales {
		if strings.Contains(strings.ToLower(copy.Name), term) ||
			strings.Contains(strings.ToLower(copy.Role), term) ||
			strings.Contains(strings.ToLower(copy.Audience), term) ||
			strings.Contains(strings.ToLower(copy.Deliverables), term) {
			return true
		}
		for _, tag := range copy.Tags {
			if strings.Contains(strings.ToLower(tag), term) {
				return true
			}
		}
	}
	return false
}
