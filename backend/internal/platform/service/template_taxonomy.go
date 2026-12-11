package service

import (
	"slices"
	"strings"
)

const (
	// MaxTemplateTags caps the total tags allowed on a single AI employee template.
	MaxTemplateTags = 5
	// MinPublishTemplateTags requires at least two tags before publishing a template.
	MinPublishTemplateTags = 2
	// MinPublishTemplateTagDimensions requires tags to span at least two distinct dimensions on publish.
	MinPublishTemplateTagDimensions = 2
	// MaxTemplateQueryTags caps the number of tag query filters in a list request.
	MaxTemplateQueryTags = 18
)

const (
	TagDimensionCapability    = "capability"
	TagDimensionCollaboration = "collaboration"
	TagDimensionEcosystem     = "ecosystem"
)

// TemplateIndustryDef describes an industry primary category and its role subcategories.
type TemplateIndustryDef struct {
	Key           string
	Group         string
	Subcategories []string
}

// TemplateTagDef describes a canonical controlled tag and its dimension.
type TemplateTagDef struct {
	Tag       string
	Dimension string
	EN        string
}

var templateIndustryDefs = []TemplateIndustryDef{
	{
		Key:   "ecommerce",
		Group: "core",
		Subcategories: []string{
			"ecommerce_visual_design",
			"ecommerce_operations",
			"ecommerce_growth",
			"ecommerce_support",
			"ecommerce_supply_chain",
		},
	},
	{
		Key:   "software",
		Group: "core",
		Subcategories: []string{
			"software_fullstack",
			"software_delivery",
			"software_product",
			"software_qa",
			"software_devops",
		},
	},
	{
		Key:   "content_marketing",
		Group: "core",
		Subcategories: []string{
			"marketing_content",
			"marketing_brand",
			"marketing_video",
			"marketing_growth",
		},
	},
	{
		Key:   "enterprise_service",
		Group: "core",
		Subcategories: []string{
			"enterprise_sales",
			"enterprise_cs",
			"enterprise_presales",
			"enterprise_delivery",
		},
	},
	{
		Key:   "finance",
		Group: "core",
		Subcategories: []string{
			"finance_market",
			"finance_research",
			"finance_reconciliation",
			"finance_compliance",
		},
	},
	{
		Key:   "general",
		Group: "core",
		Subcategories: []string{
			"general_meeting",
			"general_analytics",
			"general_hr_admin",
			"general_legal_doc",
		},
	},
	{
		Key:   "manufacturing",
		Group: "extended",
		Subcategories: []string{
			"manufacturing_production",
			"manufacturing_quality",
			"manufacturing_supply",
		},
	},
	{
		Key:   "healthcare",
		Group: "extended",
		Subcategories: []string{
			"healthcare_service",
			"healthcare_research",
			"healthcare_ops",
		},
	},
	{
		Key:   "education",
		Group: "extended",
		Subcategories: []string{
			"education_teaching",
			"education_counseling",
			"education_enrollment",
		},
	},
}

var legacyTemplateCategories = map[string][]string{
	"engineering": {"engineering", "software_fullstack", "software_delivery", "software_qa", "software_devops"},
	"marketing":   {"marketing", "marketing_content", "marketing_brand", "marketing_video", "marketing_growth", "ecommerce_visual_design", "ecommerce_operations"},
	"sales":       {"sales", "enterprise_sales", "enterprise_cs", "enterprise_presales", "ecommerce_support"},
	"analytics":   {"analytics", "ecommerce_growth", "finance_market", "finance_research", "finance_reconciliation", "software_product", "general_analytics"},
	"office":      {"office", "general_meeting", "general_hr_admin", "general_legal_doc", "enterprise_delivery"},
}

var templateTagDefs = []TemplateTagDef{
	// Dimension 1: 核心能力 (capability)
	{Tag: "数据分析", Dimension: TagDimensionCapability, EN: "Data Analysis"},
	{Tag: "文案创作", Dimension: TagDimensionCapability, EN: "Copywriting"},
	{Tag: "视觉视频", Dimension: TagDimensionCapability, EN: "Visual & Video"},
	{Tag: "代码研发", Dimension: TagDimensionCapability, EN: "Coding & Dev"},
	{Tag: "情报调研", Dimension: TagDimensionCapability, EN: "Research & Intel"},
	{Tag: "流程跟进", Dimension: TagDimensionCapability, EN: "Workflow & Tracking"},
	// Dimension 2: 协作方式 (collaboration)
	{Tag: "定时巡检", Dimension: TagDimensionCollaboration, EN: "Scheduled Patrol"},
	{Tag: "人工审批", Dimension: TagDimensionCollaboration, EN: "Human Approval"},
	{Tag: "多渠道分发", Dimension: TagDimensionCollaboration, EN: "Multi-Channel"},
	{Tag: "并行处理", Dimension: TagDimensionCollaboration, EN: "Parallel Tasks"},
	{Tag: "知识沉淀", Dimension: TagDimensionCollaboration, EN: "Knowledge Base"},
	// Dimension 3: 工具生态 (ecosystem)
	{Tag: "开箱即用", Dimension: TagDimensionEcosystem, EN: "Ready to Use"},
	{Tag: "表格与PPT", Dimension: TagDimensionEcosystem, EN: "Excel & PPT"},
	{Tag: "IM与文档", Dimension: TagDimensionEcosystem, EN: "IM & Docs"},
	{Tag: "代码与仓库", Dimension: TagDimensionEcosystem, EN: "Git & Code"},
	{Tag: "CRM与地图", Dimension: TagDimensionEcosystem, EN: "CRM & Maps"},
	{Tag: "联网与行情", Dimension: TagDimensionEcosystem, EN: "Web & Market Data"},
	{Tag: "多模态生成", Dimension: TagDimensionEcosystem, EN: "Image & Video AI"},
}

var (
	industryByKey       = map[string]TemplateIndustryDef{}
	subcategoryIndustry = map[string]string{}
	tagDefByLower       = map[string]TemplateTagDef{}
	tagRankByLower      = map[string]int{}
)

func init() {
	for _, ind := range templateIndustryDefs {
		industryByKey[ind.Key] = ind
		for _, sub := range ind.Subcategories {
			subcategoryIndustry[sub] = ind.Key
		}
	}
	for i, def := range templateTagDefs {
		key := strings.ToLower(def.Tag)
		tagDefByLower[key] = def
		tagRankByLower[key] = i
	}
}

// NormalizeTemplateIndustry trims and maps legacy industry identifiers into canonical keys.
func NormalizeTemplateIndustry(industry, category string) string {
	ind := strings.TrimSpace(industry)
	cat := strings.TrimSpace(category)
	switch ind {
	case "retail":
		return "ecommerce"
	case "internet":
		if cat == "marketing" || strings.HasPrefix(cat, "marketing_") {
			return "content_marketing"
		}
		return "software"
	case "":
		if inferred := IndustryForCategory(cat); inferred != "" {
			return inferred
		}
		return ""
	default:
		return ind
	}
}

// IsValidTemplateIndustry reports whether industry is a canonical industry key.
func IsValidTemplateIndustry(industry string) bool {
	_, ok := industryByKey[industry]
	return ok
}

// IsValidTemplateSubcategory reports whether category is a canonical industry subcategory key.
func IsValidTemplateSubcategory(category string) bool {
	_, ok := subcategoryIndustry[category]
	return ok
}

// IndustryForCategory returns the owning canonical industry for a canonical subcategory, or "".
func IndustryForCategory(category string) string {
	return subcategoryIndustry[strings.TrimSpace(category)]
}

// IsValidTemplateCategoryForIndustry reports whether category belongs to industry.
func IsValidTemplateCategoryForIndustry(industry, category string) bool {
	owner, ok := subcategoryIndustry[category]
	return ok && owner == industry
}

// IsValidQueryIndustry accepts canonical industries plus legacy aliases (retail, internet).
func IsValidQueryIndustry(industry string) bool {
	if industry == "" {
		return true
	}
	if IsValidTemplateIndustry(industry) {
		return true
	}
	return industry == "retail" || industry == "internet"
}

// IsValidQueryCategory accepts canonical subcategories plus legacy flat categories.
func IsValidQueryCategory(category string) bool {
	if category == "" {
		return true
	}
	if IsValidTemplateSubcategory(category) {
		return true
	}
	_, ok := legacyTemplateCategories[category]
	return ok
}

// ExpandQueryCategory returns all stored category values matched by a query category filter.
func ExpandQueryCategory(category string) []string {
	cat := strings.TrimSpace(category)
	if cat == "" {
		return nil
	}
	if expanded, ok := legacyTemplateCategories[cat]; ok {
		return slices.Clone(expanded)
	}
	return []string{cat}
}

// CanonicalTemplateTag resolves a tag string against the controlled multi-dimensional tag library.
func CanonicalTemplateTag(raw string) (TemplateTagDef, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return TemplateTagDef{}, false
	}
	def, ok := tagDefByLower[strings.ToLower(trimmed)]
	return def, ok
}

// TemplateTagDimension returns the dimension key for a canonical tag, or "" for non-canonical tags.
func TemplateTagDimension(tag string) string {
	def, ok := CanonicalTemplateTag(tag)
	if !ok {
		return ""
	}
	return def.Dimension
}

// GroupQueryTagsByDimension splits lowercased query tags into dimension buckets for faceted filtering.
// Tags in the same dimension match with OR; tags across different dimensions match with AND.
func GroupQueryTagsByDimension(tags []string) (capability, collaboration, ecosystem, other []string) {
	seen := map[string]bool{}
	for _, raw := range tags {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		lower := strings.ToLower(trimmed)
		if seen[lower] {
			continue
		}
		seen[lower] = true
		switch TemplateTagDimension(trimmed) {
		case TagDimensionCapability:
			capability = append(capability, lower)
		case TagDimensionCollaboration:
			collaboration = append(collaboration, lower)
		case TagDimensionEcosystem:
			ecosystem = append(ecosystem, lower)
		default:
			other = append(other, lower)
		}
	}
	return capability, collaboration, ecosystem, other
}

// SortTemplateTags orders canonical tags in taxonomy order followed by any legacy tags alphabetically.
func SortTemplateTags(tags []string) []string {
	out := slices.Clone(tags)
	slices.SortFunc(out, func(a, b string) int {
		ra, okA := tagRankByLower[strings.ToLower(a)]
		rb, okB := tagRankByLower[strings.ToLower(b)]
		if okA && okB {
			return ra - rb
		}
		if okA {
			return -1
		}
		if okB {
			return 1
		}
		return strings.Compare(strings.ToLower(a), strings.ToLower(b))
	})
	return out
}

func normalizeTemplateTags(rawTags []string, sortCanonical bool) []string {
	if len(rawTags) == 0 {
		return nil
	}
	seen := map[string]bool{}
	tags := make([]string, 0, len(rawTags))
	for _, raw := range rawTags {
		tag := strings.TrimSpace(raw)
		if tag == "" {
			continue
		}
		if def, ok := CanonicalTemplateTag(tag); ok {
			tag = def.Tag
		}
		key := strings.ToLower(tag)
		if seen[key] {
			continue
		}
		seen[key] = true
		tags = append(tags, tag)
	}
	if sortCanonical {
		return SortTemplateTags(tags)
	}
	return tags
}

func validateTemplateTaxonomy(industry, category string, tags []string, publish bool) error {
	if industry != "" && !IsValidTemplateIndustry(industry) {
		return Fail("invalid_template_content", 400, "行业无效")
	}
	if category != "" {
		if !IsValidTemplateSubcategory(category) {
			return Fail("invalid_template_content", 400, "细分方向无效")
		}
		if industry != "" && !IsValidTemplateCategoryForIndustry(industry, category) {
			return Fail("invalid_template_content", 400, "细分方向与所选行业不匹配")
		}
	}
	if publish && (industry == "" || category == "") {
		return Fail("invalid_template_content", 400, "请补齐行业大类与细分方向")
	}
	if len(tags) > MaxTemplateTags {
		return Fail("invalid_template_content", 400, "标签最多 5 个")
	}
	dims := map[string]bool{}
	for _, tag := range tags {
		if strings.TrimSpace(tag) == "" || len([]rune(tag)) > 24 {
			return Fail("invalid_template_content", 400, "标签格式无效")
		}
		def, ok := CanonicalTemplateTag(tag)
		if !ok {
			return Fail("invalid_template_content", 400, "标签需从标准多维度标签库中选择")
		}
		dims[def.Dimension] = true
	}
	if publish {
		if len(tags) < MinPublishTemplateTags {
			return Fail("invalid_template_content", 400, "发布前需选择 2–5 个标签")
		}
		if len(dims) < MinPublishTemplateTagDimensions {
			return Fail("invalid_template_content", 400, "发布前标签需至少覆盖 2 个不同维度")
		}
	}
	return nil
}
