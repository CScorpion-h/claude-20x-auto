package webui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/claude-20max-auto/claude-sepa/internal/jobs"
	"github.com/claude-20max-auto/claude-sepa/internal/proxyutil"
	"github.com/google/uuid"
)

func (s *Server) handleJobCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	var req struct {
		Email    string `json:"email"`
		ProxyURL string `json:"proxyUrl"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, err)
		return
	}
	email := strings.TrimSpace(strings.ToLower(req.Email))
	if email == "" {
		writeErr(w, fmt.Errorf("需要 email"))
		return
	}

	jobID := uuid.NewString()
	var proxyID, proxyURL, exitIP string

	if strings.TrimSpace(req.ProxyURL) != "" {
		item, err := s.ProxyPool.AcquireURL(req.ProxyURL, jobID, email)
		if err != nil {
			writeErr(w, err)
			return
		}
		proxyID, proxyURL, exitIP = item.ID, item.URL, item.ExitIP
	} else {
		item, err := s.ProxyPool.Acquire(jobID, email)
		if err != nil {
			writeErr(w, err)
			return
		}
		proxyID, proxyURL, exitIP = item.ID, item.URL, item.ExitIP
	}

	// Create with predetermined ID by updating after create — jobs.Create generates ID.
	// So rebind proxy to the actual created job id.
	job, err := s.Jobs.Create(email, proxyID, proxyURL)
	if err != nil {
		_ = s.ProxyPool.Release(proxyID, false, "")
		writeErr(w, err)
		return
	}
	_ = s.ProxyPool.SetBound(proxyID, job.ID, email)
	_ = s.Jobs.Update(job.ID, func(j *jobs.Job) {
		j.ExitIP = exitIP
		j.Phase = jobs.PhaseCreated
	})

	// normalize display
	if _, err := proxyutil.Normalize(proxyURL); err == nil {
		s.Jobs.Log(job.ID, "创建任务，绑定代理 "+maskProxy(proxyURL)+"（一号一 IP）")
	}
	writeJSON(w, s.Jobs.Get(job.ID))
}
