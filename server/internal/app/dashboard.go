package app

import (
	"net/http"
	"sort"
)

type dashboardOverview struct {
	ResumeCount             int          `json:"resumeCount"`
	CompletedInterviewCount int          `json:"completedInterviewCount"`
	OpenTaskCount           int          `json:"openTaskCount"`
	ActiveInterviewCount    int          `json:"activeInterviewCount"`
	ActiveInterviews        []*Interview `json:"activeInterviews"`
}

func (s *Server) dashboardRoutes() {
	s.route("GET /api/v1/dashboard", true, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		result := dashboardOverview{ActiveInterviews: []*Interview{}}
		for _, resume := range d.Resumes {
			if resume.OwnerID == u.ID && !resume.Deleted {
				result.ResumeCount++
			}
		}
		for _, interview := range d.Interviews {
			if interview.OwnerID != u.ID || interview.Deleted {
				continue
			}
			if interview.Status == "COMPLETED" {
				result.CompletedInterviewCount++
			} else {
				result.ActiveInterviewCount++
				result.ActiveInterviews = append(result.ActiveInterviews, interview)
			}
		}
		for _, task := range d.Tasks {
			if task.OwnerID == u.ID && !task.Done {
				result.OpenTaskCount++
			}
		}
		sort.Slice(result.ActiveInterviews, func(i, j int) bool {
			left, right := result.ActiveInterviews[i], result.ActiveInterviews[j]
			if left.CreatedAt.Equal(right.CreatedAt) {
				return left.ID > right.ID
			}
			return left.CreatedAt.After(right.CreatedAt)
		})
		if len(result.ActiveInterviews) > 3 {
			result.ActiveInterviews = result.ActiveInterviews[:3]
		}
		return result, nil
	})
}
