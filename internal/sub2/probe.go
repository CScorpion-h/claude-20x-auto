package sub2

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type ProbeResult struct {
	OK            bool   `json:"ok"`
	AuthMode      string `json:"authMode"`
	LatencyMs     int64  `json:"latencyMs"`
	Group         string `json:"group,omitempty"`
	ResolvedGroup int    `json:"resolvedGroup,omitempty"`
	GroupName     string `json:"groupName,omitempty"`
	Message       string `json:"message"`
}

// ProbeConnection 对齐 gpt-register：鉴权后 GET /api/v1/admin/accounts 探测连通性；
// 若配置了分组名称/ID，再解析确认分组存在。
func ProbeConnection(cfg Config) (*ProbeResult, error) {
	api := NewAPIFromConfig(cfg)
	if !api.CanAuth() {
		return &ProbeResult{OK: false, AuthMode: "none", Message: "请配置 api_key，或管理员 email+password"}, fmt.Errorf("未配置鉴权")
	}
	out := &ProbeResult{AuthMode: cfg.AuthMode(), Group: strings.TrimSpace(cfg.Group)}
	start := time.Now()

	headers, err := api.AuthHeaders()
	if err != nil {
		out.Message = err.Error()
		return out, err
	}

	u, _ := url.Parse(api.BaseURL + "/api/v1/admin/accounts")
	q := u.Query()
	q.Set("page", "1")
	q.Set("page_size", "1")
	u.RawQuery = q.Encode()

	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		out.Message = err.Error()
		return out, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := api.HTTP.Do(req)
	if err != nil {
		out.Message = err.Error()
		return out, err
	}
	data, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	out.LatencyMs = time.Since(start).Milliseconds()
	if resp.StatusCode >= 400 {
		err = fmt.Errorf("SUB 连接检测失败: HTTP %d %s", resp.StatusCode, truncate(string(data), 200))
		out.Message = err.Error()
		return out, err
	}

	msg := fmt.Sprintf("连接成功（%s）", out.AuthMode)
	if g := strings.TrimSpace(cfg.Group); g != "" {
		gid, gerr := api.ResolveGroupID(g)
		if gerr != nil {
			out.Message = msg + "；但分组解析失败: " + gerr.Error()
			return out, gerr
		}
		out.ResolvedGroup = gid
		// 附带名称
		if groups, lerr := api.ListGroups(); lerr == nil {
			want := strconv.Itoa(gid)
			for _, item := range groups {
				if item.ID == want {
					out.GroupName = item.Name
					break
				}
			}
		}
		if out.GroupName != "" {
			msg = fmt.Sprintf("%s · 分组 %s（ID=%d）", msg, out.GroupName, gid)
		} else {
			msg = fmt.Sprintf("%s · 分组 ID=%d", msg, gid)
		}
	}
	out.OK = true
	out.Message = msg
	return out, nil
}
