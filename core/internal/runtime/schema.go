package runtime

import (
	"slices"
	"strings"
)

// NormalizeTools returns deep-copied tools whose JSON Schemas are normalized
// across OpenAI, DeepSeek, Ollama, Pi, Codex, and ACP adapters (flattening
// nullable anyOf/oneOf unions, enforcing uniform map[string]any objects, valid
// required arrays, and clean array items).
func NormalizeTools(tools []Tool, strict bool) []Tool {
	if len(tools) == 0 {
		return nil
	}
	out := make([]Tool, len(tools))
	for i, tool := range tools {
		tool.Schema = NormalizeSchema(tool.Schema, strict)
		out[i] = tool
	}
	return out
}

// NormalizeSchema deep-clones and normalizes a JSON Schema object for provider
// compatibility without mutating the input map.
func NormalizeSchema(raw map[string]any, strict bool) map[string]any {
	if raw == nil {
		return map[string]any{"type": "object", "properties": map[string]any{}, "required": []string{}, "additionalProperties": false}
	}
	out := normalizeNode(raw, strict)
	if out["type"] == nil {
		out["type"] = "object"
	}
	if out["type"] == "object" {
		if _, ok := out["properties"]; !ok {
			out["properties"] = map[string]any{}
		}
		if _, ok := out["required"]; !ok {
			out["required"] = []string{}
		}
		if strict {
			if _, ok := out["additionalProperties"]; !ok {
				out["additionalProperties"] = false
			}
		}
	}
	return out
}

func asSchemaMap(v any) map[string]any {
	switch m := v.(type) {
	case map[string]any:
		return m
	case map[string]string:
		out := make(map[string]any, len(m))
		for k, val := range m {
			out[k] = val
		}
		return out
	default:
		return nil
	}
}

func toSchemaSlice(v any) []map[string]any {
	switch s := v.(type) {
	case []map[string]any:
		return s
	case []any:
		out := make([]map[string]any, 0, len(s))
		for _, item := range s {
			if m := asSchemaMap(item); m != nil {
				out = append(out, m)
			}
		}
		return out
	default:
		return nil
	}
}

func toStringSlice(v any) []string {
	switch s := v.(type) {
	case []string:
		return slices.Clone(s)
	case []any:
		out := make([]string, 0, len(s))
		for _, item := range s {
			if str, ok := item.(string); ok {
				out = append(out, str)
			}
		}
		return out
	default:
		return nil
	}
}

func flattenUnion(variants []map[string]any, parentDesc string, strict bool) map[string]any {
	var nonNull []map[string]any
	for _, branch := range variants {
		if branch["type"] == "null" {
			continue
		}
		nonNull = append(nonNull, normalizeNode(branch, strict))
	}
	if len(nonNull) == 0 {
		res := map[string]any{"type": "string"}
		if parentDesc != "" {
			res["description"] = parentDesc
		}
		return res
	}
	if len(nonNull) == 1 {
		res := nonNull[0]
		if parentDesc != "" && res["description"] == nil {
			res["description"] = parentDesc
		}
		return res
	}
	// If all branches are objects, merge their properties conservatively so
	// strict providers that reject anyOf/oneOf still accept the schema.
	allObjects := true
	mergedProps := map[string]any{}
	for _, b := range nonNull {
		if b["type"] != "object" {
			allObjects = false
			break
		}
		if props := asSchemaMap(b["properties"]); props != nil {
			for k, v := range props {
				mergedProps[k] = v
			}
		}
	}
	if allObjects {
		res := map[string]any{
			"type":       "object",
			"properties": mergedProps,
			"required":   []string{},
		}
		if strict {
			res["additionalProperties"] = false
		}
		if parentDesc != "" {
			res["description"] = parentDesc
		}
		return res
	}
	res := nonNull[0]
	if parentDesc != "" && res["description"] == nil {
		res["description"] = parentDesc
	}
	return res
}

func normalizeNode(src map[string]any, strict bool) map[string]any {
	parentDesc, _ := src["description"].(string)
	parentDesc = strings.TrimSpace(parentDesc)

	// Flatten anyOf / oneOf unions for broad provider compatibility.
	for _, key := range []string{"anyOf", "oneOf"} {
		if rawVariants, ok := src[key]; ok {
			if variants := toSchemaSlice(rawVariants); len(variants) > 0 {
				return flattenUnion(variants, parentDesc, strict)
			}
		}
	}

	out := make(map[string]any, len(src))
	for k, v := range src {
		switch k {
		case "description":
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				out[k] = strings.TrimSpace(s)
			}
		case "type":
			// Handle JSON Schema 2020-12 nullable type arrays like ["string", "null"].
			if types := toStringSlice(v); len(types) > 0 {
				for _, t := range types {
					if t != "null" {
						out["type"] = t
						break
					}
				}
			} else if s, ok := v.(string); ok && s != "" {
				out["type"] = s
			}
		case "properties":
			if props := asSchemaMap(v); props != nil {
				clean := make(map[string]any, len(props))
				for pk, pv := range props {
					if pm := asSchemaMap(pv); pm != nil {
						clean[pk] = normalizeNode(pm, strict)
					}
				}
				out["properties"] = clean
			}
		case "items":
			if itemMap := asSchemaMap(v); itemMap != nil {
				out["items"] = normalizeNode(itemMap, strict)
			}
		case "required":
			// Validated against properties below.
		case "enum":
			if rawList, ok := v.([]any); ok && len(rawList) > 0 {
				allStrings := true
				strList := make([]string, 0, len(rawList))
				for _, item := range rawList {
					s, ok := item.(string)
					if !ok {
						allStrings = false
						break
					}
					strList = append(strList, s)
				}
				if allStrings {
					out["enum"] = strList
				} else {
					out["enum"] = slices.Clone(rawList)
				}
			} else if list := toStringSlice(v); len(list) > 0 {
				out["enum"] = list
			}
		case "additionalProperties":
			if b, ok := v.(bool); ok {
				out["additionalProperties"] = b
			} else if m := asSchemaMap(v); m != nil {
				out["additionalProperties"] = normalizeNode(m, strict)
			}
		case "minimum", "maximum", "minItems", "maxItems", "minLength", "maxLength":
			// Keep numeric bounds for standard JSON Schema validators; omit in
			// stripped/non-strict Ollama mode only when needed (preserve here for strict).
			out[k] = v
		default:
			out[k] = v
		}
	}

	if _, hasProps := out["properties"]; hasProps && out["type"] == nil {
		out["type"] = "object"
	}
	if out["type"] == "object" {
		props, _ := out["properties"].(map[string]any)
		if props == nil {
			props = map[string]any{}
			out["properties"] = props
		}
		rawReq := toStringSlice(src["required"])
		req := make([]string, 0, len(rawReq))
		for _, field := range rawReq {
			if _, exists := props[field]; exists && !slices.Contains(req, field) {
				req = append(req, field)
			}
		}
		out["required"] = req
		if strict {
			if _, ok := out["additionalProperties"]; !ok {
				out["additionalProperties"] = false
			}
		}
	}
	if out["type"] == "array" {
		if _, ok := out["items"]; !ok {
			out["items"] = map[string]any{"type": "string"}
		}
	}
	return out
}
