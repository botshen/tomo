package room

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// WorkflowTemplate represents a reusable collaboration playbook, either built
// into Tomo or loaded from a project's .tomo/workflows/*.md directory.
type WorkflowTemplate struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	TitleEN     string   `json:"title_en,omitempty"`
	Description string   `json:"description"`
	DescEN      string   `json:"description_en,omitempty"`
	Source      string   `json:"source"` // "builtin" or "project"
	File        string   `json:"file,omitempty"`
	Mode        string   `json:"mode,omitempty"` // "review", "fix", "design", "delivery", "custom"
	Tags        []string `json:"tags,omitempty"`
	Prompt      string   `json:"prompt"`
}

func builtinWorkflows() []WorkflowTemplate {
	return []WorkflowTemplate{
		{
			ID:          "builtin:code-review",
			Title:       "交叉代码审查",
			TitleEN:     "Cross-Model Code Review",
			Description: "只读分片审阅近期改动，聚焦竞态/边界/回归风险，阻塞项打回修复后复审",
			DescEN:      "Read-only sharded code review focusing on races, edge cases, and regressions with re-verification",
			Source:      "builtin",
			Mode:        "review",
			Tags:        []string{"review", "readonly"},
			Prompt: "请对当前工作区改动进行严格、独立的只读代码 Review（严禁改文件或执行写命令）：\n" +
				"1. 先按模块梳理本次改动范围与核心调用链，若改动文件较多请分片并行审查；\n" +
				"2. 重点排查：并发竞态与锁边界、错误处理与资源泄漏、向后兼容性、边界输入与安全越权；\n" +
				"3. 按「阻塞项 / 建议优化 / 验证结论」输出，每条问题必须给出精确文件路径与行号依据；\n" +
				"4. 若存在阻塞项，请明确给出最小修复方案并在修复后复核。",
		},
		{
			ID:          "builtin:bug-fix",
			Title:       "Bug 定位与修复闭环",
			TitleEN:     "Bug Triage & Fix Loop",
			Description: "先查证根因与复现路径，最小改动修复并补回归测试，最后独立复核",
			DescEN:      "Reproduce and trace root cause first, apply minimal fix with regression tests, then verify",
			Source:      "builtin",
			Mode:        "fix",
			Tags:        []string{"bug", "test"},
			Prompt: "请按工程闭环定位并修复以下问题：\n" +
				"1. **根因定位**：先查阅源码与日志/测试复现现象，给出确凿根因证据，不要凭空猜测；\n" +
				"2. **最小修复**：仅修改与根因直接相关的代码，保持现有接口与风格一致；\n" +
				"3. **回归验证**：补充针对该 Bug 的自动化单测，运行全量相关测试（含 race/lint 检查）确认通过；\n" +
				"4. **交付说明**：简要汇报根因、改动文件清单与验证结果。\n\n问题描述：",
		},
		{
			ID:          "builtin:arch-review",
			Title:       "多模型架构与方案评审",
			TitleEN:     "Multi-Model Architecture Review",
			Description: "并行委派多位成员独立评估技术方案，汇总取舍、风险与 P0 建议",
			DescEN:      "Dispatch parallel independent evaluations across invited teammates and synthesize trade-offs",
			Source:      "builtin",
			Mode:        "design",
			Tags:        []string{"architecture", "parallel"},
			Prompt: "请组织群内成员对以下技术方案进行并行独立只读评审：\n" +
				"1. 各自独立分析架构合理性、性能瓶颈、维护成本与最容易踩坑的边界条件（不要互相抄袭结论）；\n" +
				"2. 明确指出 P0 级阻塞风险与可替代方案；\n" +
				"3. 最后汇总共识、分歧点以及推荐的最小可行落地步骤。\n\n待评审主题：",
		},
		{
			ID:          "builtin:feature-delivery",
			Title:       "功能开发与自测交付",
			TitleEN:     "Feature Build & Verification",
			Description: "拆解设计→编码实现→单测与构建验证→整理改动摘要与残留风险",
			DescEN:      "Plan, implement with unit tests, run build/test checks, and deliver a structured change summary",
			Source:      "builtin",
			Mode:        "delivery",
			Tags:        []string{"feature", "delivery"},
			Prompt: "请端到端完成以下需求开发并完成自测交付：\n" +
				"1. 先快速对齐受影响模块与边界条件，避免过度设计；\n" +
				"2. 分模块落地实现并补齐核心单测；\n" +
				"3. 运行对应测试与构建检查确认全部通过；\n" +
				"4. 交付时给出改动文件列表、验证命令与结果、以及需要注意的兼容或配置项。\n\n需求描述：",
		},
	}
}

// LoadWorkflows returns project-defined .tomo/workflows/*.md templates (when
// workDir is valid) followed by Tomo's built-in collaboration playbooks.
func LoadWorkflows(workDir string) []WorkflowTemplate {
	var out []WorkflowTemplate
	if workDir != "" && filepath.IsAbs(workDir) {
		out = append(out, loadProjectWorkflows(workDir)...)
	}
	out = append(out, builtinWorkflows()...)
	return out
}

func loadProjectWorkflows(workDir string) []WorkflowTemplate {
	root, err := os.OpenRoot(workDir)
	if err != nil {
		return nil
	}
	defer root.Close()
	for _, p := range []string{".tomo", filepath.Join(".tomo", "workflows")} {
		info, err := root.Lstat(p)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil
		}
	}
	entries, err := fs.ReadDir(root.FS(), ".tomo/workflows")
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() || e.Type()&os.ModeSymlink != 0 || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	if len(names) > 32 {
		names = names[:32]
	}
	const maxWorkflowBytes = 32 << 10
	var out []WorkflowTemplate
	for _, name := range names {
		rel := filepath.Join(".tomo", "workflows", name)
		info, err := root.Lstat(rel)
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() > maxWorkflowBytes {
			continue
		}
		f, err := root.Open(rel)
		if err != nil {
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(f, maxWorkflowBytes+1))
		_ = f.Close()
		if readErr != nil || len(data) == 0 || len(data) > maxWorkflowBytes {
			continue
		}
		tpl := parseWorkflowMarkdown(name, string(data))
		if tpl.Prompt != "" {
			out = append(out, tpl)
		}
	}
	return out
}

func parseWorkflowMarkdown(filename, raw string) WorkflowTemplate {
	base := strings.TrimSuffix(filename, filepath.Ext(filename))
	tpl := WorkflowTemplate{
		ID:     "project:" + base,
		Title:  base,
		Source: "project",
		File:   ".tomo/workflows/" + filename,
		Mode:   "custom",
	}
	text := strings.ReplaceAll(raw, "\r\n", "\n")
	body := strings.TrimSpace(text)

	// Parse optional lightweight YAML-style frontmatter delimited by --- lines.
	if strings.HasPrefix(body, "---\n") {
		rest := body[4:]
		if idx := strings.Index(rest, "\n---"); idx >= 0 {
			meta := rest[:idx]
			after := rest[idx+4:]
			body = strings.TrimSpace(strings.TrimPrefix(after, "\n"))
			for _, line := range strings.Split(meta, "\n") {
				k, v, ok := strings.Cut(line, ":")
				if !ok {
					continue
				}
				k = strings.ToLower(strings.TrimSpace(k))
				v = strings.Trim(strings.TrimSpace(v), `"'`)
				switch k {
				case "title":
					if v != "" {
						tpl.Title = v
					}
				case "title_en":
					tpl.TitleEN = v
				case "description", "desc":
					tpl.Description = v
				case "description_en", "desc_en":
					tpl.DescEN = v
				case "mode":
					if v != "" {
						tpl.Mode = v
					}
				case "tags":
					for _, tag := range strings.Split(strings.Trim(v, "[]"), ",") {
						tag = strings.Trim(strings.TrimSpace(tag), `"'`)
						if tag != "" {
							tpl.Tags = append(tpl.Tags, tag)
						}
					}
				}
			}
		}
	}

	// If title wasn't set in frontmatter, derive from leading "# Heading".
	if tpl.Title == base && strings.HasPrefix(body, "# ") {
		if nl := strings.IndexByte(body, '\n'); nl > 2 {
			heading := strings.TrimSpace(body[2:nl])
			if heading != "" {
				tpl.Title = heading
				body = strings.TrimSpace(body[nl+1:])
			}
		}
	}
	if tpl.Description == "" {
		firstLine := body
		if nl := strings.IndexByte(firstLine, '\n'); nl >= 0 {
			firstLine = firstLine[:nl]
		}
		tpl.Description = truncateRunes(strings.TrimSpace(firstLine), 80)
	}
	tpl.Prompt = body
	return tpl
}

// RoomWorkflows lists available project and built-in workflow playbooks for a room.
func (s *Service) RoomWorkflows(roomID string) ([]WorkflowTemplate, error) {
	s.mu.RLock()
	rm, ok := s.rooms[roomID]
	s.mu.RUnlock()
	if !ok {
		return nil, ErrRoomNotFound
	}
	return LoadWorkflows(rm.WorkDir), nil
}
