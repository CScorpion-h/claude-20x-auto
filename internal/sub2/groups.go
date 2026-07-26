package sub2

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type Group struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ListGroups 对齐 gpt-register：GET /api/v1/admin/groups
func (a *APIClient) ListGroups() ([]Group, error) {
	headers, err := a.AuthHeaders()
	if err != nil {
		return nil, err
	}
	var out []Group
	page := 1
	for {
		u, _ := url.Parse(a.BaseURL + "/api/v1/admin/groups")
		q := u.Query()
		q.Set("page", strconv.Itoa(page))
		q.Set("page_size", "200")
		u.RawQuery = q.Encode()

		req, err := http.NewRequest(http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, err
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}

		resp, err := a.HTTP.Do(req)
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 400 {
			return nil, fmt.Errorf("sub2api groups -> HTTP %d: %s", resp.StatusCode, string(data))
		}

		items, total := extractPagedItems(data)
		for _, raw := range items {
			m, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			id := strings.TrimSpace(fmt.Sprint(m["id"]))
			if id == "" || id == "<nil>" {
				continue
			}
			name := ""
			if v, ok := m["name"].(string); ok {
				name = strings.TrimSpace(v)
			}
			out = append(out, Group{ID: id, Name: name})
		}
		if len(items) == 0 || page*200 >= total || len(items) < 200 {
			break
		}
		page++
	}
	return out, nil
}

// ResolveGroupID 对齐 gpt-register：配置值可填分组 ID 或名称（忽略大小写）。
func (a *APIClient) ResolveGroupID(nameOrID string) (int, error) {
	value := strings.TrimSpace(nameOrID)
	if value == "" {
		return 0, nil
	}
	groups, err := a.ListGroups()
	if err != nil {
		return 0, err
	}
	wantName := strings.ToLower(value)
	for _, g := range groups {
		if g.ID == value || strings.ToLower(g.Name) == wantName {
			n, err := strconv.Atoi(g.ID)
			if err != nil {
				return 0, fmt.Errorf("分组 ID 非数字: %s", g.ID)
			}
			return n, nil
		}
	}
	return 0, fmt.Errorf("SUB 分组不存在: %s", value)
}

func extractPagedItems(data []byte) ([]any, int) {
	var parsed any
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, 0
	}
	m, ok := parsed.(map[string]any)
	if !ok {
		return nil, 0
	}
	// 常见 envelope: {data:{items:[], total:N}} 或 {data:[], total:N} 或 {items:[]}
	inner := m
	if dataObj, ok := m["data"].(map[string]any); ok {
		inner = dataObj
	}
	total := 0
	for _, k := range []string{"total", "Total", "count"} {
		if v, ok := inner[k]; ok {
			total, _ = strconv.Atoi(fmt.Sprint(v))
			break
		}
		if v, ok := m[k]; ok {
			total, _ = strconv.Atoi(fmt.Sprint(v))
			break
		}
	}
	for _, k := range []string{"items", "list", "groups", "data"} {
		if arr, ok := inner[k].([]any); ok {
			if total == 0 {
				total = len(arr)
			}
			return arr, total
		}
	}
	if arr, ok := m["data"].([]any); ok {
		if total == 0 {
			total = len(arr)
		}
		return arr, total
	}
	return nil, total
}

// ParseGroupAsInt 仅导出、无法拉分组列表时：纯数字则直接用，否则返回 0。
func ParseGroupAsInt(nameOrID string) int {
	s := strings.TrimSpace(nameOrID)
	if s == "" {
		return 0
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}
