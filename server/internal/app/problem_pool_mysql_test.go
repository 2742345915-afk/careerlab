package app

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"careerlab/server/internal/modules/catalog"
)

func publishProblemPoolForTest(t *testing.T, s *Server, pool catalog.ProblemPool) string {
	t.Helper()
	var previous sql.NullString
	if err := s.Pool().QueryRow(`SELECT active_version_id FROM catalog_heads WHERE kind='PROBLEM'`).Scan(&previous); err != nil {
		t.Fatal(err)
	}
	var previousState sql.NullString
	if previous.Valid {
		if err := s.Pool().QueryRow(`SELECT state FROM catalog_versions WHERE id=?`, previous.String).Scan(&previousState); err != nil {
			t.Fatal(err)
		}
	}
	versionID := id("pool-catalog")
	body, err := json.Marshal(pool)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Pool().Exec(`INSERT INTO catalog_versions(id,kind,name,state,payload,content_hash,validation,created_by) VALUES(?,'PROBLEM',?,'PUBLISHED',?,?,'[]',?)`, versionID, "题池集成测试", body, digest(string(body)), "pool-integration-test"); err != nil {
		t.Fatal(err)
	}
	if previous.Valid {
		if _, err = s.Pool().Exec(`UPDATE catalog_versions SET state='RETIRED' WHERE id=?`, previous.String); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.Pool().Exec(`UPDATE catalog_heads SET active_version_id=?,revision=revision+1 WHERE kind='PROBLEM'`, versionID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if previous.Valid {
			_, _ = s.Pool().Exec(`UPDATE catalog_versions SET state=? WHERE id=?`, previousState.String, previous.String)
		}
		_, _ = s.Pool().Exec(`UPDATE catalog_heads SET active_version_id=?,revision=revision+1 WHERE kind='PROBLEM'`, nullableString(previous))
		_, _ = s.Pool().Exec(`DELETE FROM catalog_versions WHERE id=?`, versionID)
	})
	return versionID
}

func nullableString(value sql.NullString) any {
	if !value.Valid {
		return nil
	}
	return value.String
}

func configuredTestPool(t *testing.T) catalog.ProblemPool {
	t.Helper()
	pool, ok := catalog.Defaults()[catalog.ProblemKind].(catalog.ProblemPool)
	if !ok || len(pool.Problems) < 3 {
		t.Fatalf("expected at least three registered original problems, got %#v", pool)
	}
	for index := range pool.Problems {
		pool.Problems[index].Topics = []string{"数组", fmt.Sprintf("topic-%d", index)}
		pool.Problems[index].Difficulty = "STANDARD"
	}
	return pool
}

func createCodingInterview(t *testing.T, s *Server, c *http.Cookie, topic, difficulty string) Interview {
	t.Helper()
	w := call(t, s, "POST", "/api/v1/interviews", map[string]any{
		"consent": true, "codingEnabled": true, "questionCount": 3, "difficulty": difficulty, "topics": []string{topic},
	}, c, false)
	mustStatus(t, w, 200)
	return value[Interview](t, w)
}

func TestMySQLProblemPoolSelectionFallbacksAndFrozenCatalogVersion(t *testing.T) {
	s, _ := mysqlTestServers(t)
	pool := configuredTestPool(t)
	versionID := publishProblemPoolForTest(t, s, pool)
	byID := map[string]catalog.Problem{}
	for _, problem := range pool.Problems {
		byID[problem.ProblemID] = problem
	}

	exactCookie := account(t, s, id("pool-exact")+"@integration.test")
	exact := createCodingInterview(t, s, exactCookie, "topic-1", "STANDARD")
	if exact.ProblemID != pool.Problems[1].ProblemID || exact.ProblemVersion != versionID || exact.ProblemSelectionFallback != "" {
		t.Fatalf("exact topic/difficulty selection was not frozen: %+v", exact)
	}
	public := call(t, s, "GET", "/api/v1/problems/"+exact.ProblemID+"?version="+versionID, nil, exactCookie, false)
	mustStatus(t, public, 200)
	problem := value[map[string]any](t, public)
	if problem["title"] != byID[exact.ProblemID].Title || problem["version"] != versionID || problem["difficulty"] != "STANDARD" {
		t.Fatalf("public frozen problem metadata mismatch: %v", problem)
	}

	recentEmail := id("pool-recent") + "@integration.test"
	recentCookie := account(t, s, recentEmail)
	used := map[string]bool{}
	for index := range pool.Problems {
		assigned := createCodingInterview(t, s, recentCookie, fmt.Sprintf("topic-%d", index), pool.Problems[index].Difficulty)
		if assigned.ProblemSelectionFallback != "" {
			t.Fatalf("expected exact selection while filling recent history: %+v", assigned)
		}
		used[assigned.ProblemID] = true
	}
	if len(used) != len(pool.Problems) {
		t.Fatalf("recent history did not cover all pool IDs: %v", used)
	}
	reused := createCodingInterview(t, s, recentCookie, "topic-1", "STANDARD")
	if reused.ProblemID != pool.Problems[1].ProblemID || reused.ProblemSelectionFallback != catalog.SelectionRecentReused {
		t.Fatalf("all matching problem IDs are recent; selection should explicitly relax recency: %+v", reused)
	}
	otherUser := account(t, s, id("pool-other")+"@integration.test")
	other := createCodingInterview(t, s, otherUser, "topic-1", "STANDARD")
	if other.ProblemID != reused.ProblemID || other.ProblemSelectionFallback != "" {
		t.Fatalf("another user's recent problem must not affect selection: %+v", other)
	}

	topicEmail := id("pool-topic") + "@integration.test"
	topicCookie := account(t, s, topicEmail)
	topicRelaxed := createCodingInterview(t, s, topicCookie, "no-such-topic", "STANDARD")
	if topicRelaxed.ProblemSelectionFallback != catalog.SelectionTopicRelaxed {
		t.Fatalf("unmatched topic should be marked as topic relaxation: %+v", topicRelaxed)
	}

	bothEmail := id("pool-both") + "@integration.test"
	bothCookie := account(t, s, bothEmail)
	seen := map[string]bool{}
	for index := range pool.Problems {
		assigned := createCodingInterview(t, s, bothCookie, fmt.Sprintf("topic-%d", index), pool.Problems[index].Difficulty)
		if assigned.ProblemSelectionFallback != "" {
			t.Fatalf("expected exact selection while seeding recent pool: %+v", assigned)
		}
		seen[assigned.ProblemID] = true
	}
	if len(seen) != len(pool.Problems) {
		t.Fatalf("seed did not cover all pool IDs: %v", seen)
	}
	bothRelaxed := createCodingInterview(t, s, bothCookie, "no-such-topic", pool.Problems[0].Difficulty)
	if bothRelaxed.ProblemSelectionFallback != catalog.SelectionTopicAndRecentRelaxed {
		t.Fatalf("when all exact pool items are recent and topic has no match, both relaxations must be recorded: %+v", bothRelaxed)
	}

	// Publishing a replacement cannot mutate an interview's selected question or snapshot.
	newPool := configuredTestPool(t)
	for index := range newPool.Problems {
		newPool.Problems[index].Title = "新发布标题 " + newPool.Problems[index].ProblemID
	}
	newVersion := publishProblemPoolForTest(t, s, newPool)
	if exact.ProblemID != pool.Problems[1].ProblemID || exact.ProblemVersion != versionID {
		t.Fatal("existing interview selection changed after a later pool publication")
	}
	reloaded := call(t, s, "GET", "/api/v1/interviews/"+exact.ID, nil, exactCookie, false)
	mustStatus(t, reloaded, 200)
	reloadedInterview := value[Interview](t, reloaded)
	if reloadedInterview.ProblemID != exact.ProblemID || reloadedInterview.ProblemVersion != versionID || reloadedInterview.ProblemSelectionFallback != exact.ProblemSelectionFallback {
		t.Fatalf("refresh changed frozen problem assignment: %+v", reloadedInterview)
	}
	oldProblem := call(t, s, "GET", "/api/v1/problems/"+exact.ProblemID+"?version="+versionID, nil, exactCookie, false)
	mustStatus(t, oldProblem, 200)
	oldDTO := value[map[string]any](t, oldProblem)
	if oldDTO["title"] != byID[exact.ProblemID].Title || oldDTO["version"] != versionID || versionID == newVersion {
		t.Fatalf("old published snapshot did not remain readable: %v", oldDTO)
	}
}
