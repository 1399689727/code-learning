package sqlite

import (
	"path/filepath"
	"testing"

	"code-learning/internal/model"
)

func TestAnalysisRunStoresBeforeAfterAndSurvivesLearningCleanup(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	project := model.Project{Language: "Go", Name: "sample", Path: "/tmp/sample"}
	if _, err := store.RegisterProject(project); err != nil {
		t.Fatal(err)
	}
	run, err := store.SaveAnalysisRun(model.AnalysisRun{ProjectPath: project.Path, Language: "Go", StandardsHash: "std", InputHash: "input", Artifacts: []model.AnalysisArtifact{{Path: "main.go", Kind: "source", InputHash: "input", Before: "before", After: "after", BeforeHash: "b", AfterHash: "a"}}})
	if err != nil {
		t.Fatal(err)
	}
	got, found, err := store.LatestAnalysis(project.Path, "full")
	if err != nil || !found {
		t.Fatalf("latest analysis: found=%v err=%v", found, err)
	}
	if got.ID != run.ID || len(got.Artifacts) != 1 || got.Artifacts[0].Before != "before" || got.Artifacts[0].After != "after" {
		t.Fatalf("snapshot mismatch: %#v", got)
	}
	if _, err := store.DeleteLearningData(project.Name); err != nil {
		t.Fatal(err)
	}
	if _, found, err := store.LatestAnalysis(project.Path, "full"); err != nil || !found {
		t.Fatalf("analysis did not survive learning clean: found=%v err=%v", found, err)
	}
}

func TestAnalysisCheckpointsUpdateReuseAndClearOnCompleteRun(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	project := model.Project{Language: "Go", Name: "sample", Path: "/tmp/sample"}
	if _, err := store.RegisterProject(project); err != nil {
		t.Fatal(err)
	}
	checkpoint := model.AnalysisCheckpoint{Stage: "source", UnitKey: "main.go", InputHash: "source-v1", Content: "annotated-v1", ContentHash: "content-v1"}
	if err := store.SaveAnalysisCheckpoint(project.Path, "standard-v1", checkpoint); err != nil {
		t.Fatal(err)
	}
	got, err := store.AnalysisCheckpoints(project.Path, "standard-v1")
	if err != nil || len(got) != 1 || got[0] != checkpoint {
		t.Fatalf("AnalysisCheckpoints() = %+v, %v; want saved checkpoint", got, err)
	}
	if other, err := store.AnalysisCheckpoints(project.Path, "standard-v2"); err != nil || len(other) != 0 {
		t.Fatalf("different standard reused checkpoint: %+v, %v", other, err)
	}
	checkpoint.InputHash = "source-v2"
	checkpoint.Content = "annotated-v2"
	checkpoint.ContentHash = "content-v2"
	if err := store.SaveAnalysisCheckpoint(project.Path, "standard-v1", checkpoint); err != nil {
		t.Fatal(err)
	}
	got, err = store.AnalysisCheckpoints(project.Path, "standard-v1")
	if err != nil || len(got) != 1 || got[0] != checkpoint {
		t.Fatalf("updated checkpoint = %+v, %v; want only latest result", got, err)
	}
	if _, err := store.SaveAnalysisRun(model.AnalysisRun{ProjectPath: project.Path, Language: "Go", StandardsHash: "standard-v1", InputHash: "project-v2"}); err != nil {
		t.Fatal(err)
	}
	got, err = store.AnalysisCheckpoints(project.Path, "standard-v1")
	if err != nil || len(got) != 0 {
		t.Fatalf("complete run did not clear checkpoints: %+v, %v", got, err)
	}
}

func TestAnalysisCheckpointsSurviveLearningCleanup(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	project := model.Project{Language: "Go", Name: "sample", Path: "/tmp/sample"}
	if _, err := store.RegisterProject(project); err != nil {
		t.Fatal(err)
	}
	checkpoint := model.AnalysisCheckpoint{Stage: "sdd", UnitKey: "batch-v1", InputHash: "batch-v1", Content: "docs", ContentHash: "docs-hash"}
	if err := store.SaveAnalysisCheckpoint(project.Path, "standard-v1", checkpoint); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DeleteLearningData(project.Name); err != nil {
		t.Fatal(err)
	}
	got, err := store.AnalysisCheckpoints(project.Path, "standard-v1")
	if err != nil || len(got) != 1 {
		t.Fatalf("learning cleanup changed checkpoints: %+v, %v", got, err)
	}
}

func TestAnalysisSnapshotsAndAttemptHistoryAreStageSpecific(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	project := model.Project{Language: "Go", Name: "sample", Path: "/tmp/sample"}
	if _, err := store.RegisterProject(project); err != nil {
		t.Fatal(err)
	}
	sdd, err := store.SaveAnalysisRun(model.AnalysisRun{ProjectPath: project.Path, Language: "Go", Stage: "sdd", StandardsHash: "sdd-std", InputHash: "project-v1", Artifacts: []model.AnalysisArtifact{{Path: "Documents/SDD/README.md", Kind: "sdd", After: "sdd snapshot"}}})
	if err != nil {
		t.Fatal(err)
	}
	comment, err := store.SaveAnalysisRun(model.AnalysisRun{ProjectPath: project.Path, Language: "Go", Stage: "comment", StandardsHash: "comment-std", InputHash: "source-v1", Artifacts: []model.AnalysisArtifact{{Path: "main.go", Kind: "source", Before: "before", After: "after"}}})
	if err != nil {
		t.Fatal(err)
	}
	gotSDD, found, err := store.LatestAnalysis(project.Path, "sdd")
	if err != nil || !found || gotSDD.ID != sdd.ID || gotSDD.Artifacts[0].After != "sdd snapshot" {
		t.Fatalf("SDD snapshot was shadowed by comment run: run=%+v found=%v err=%v", gotSDD, found, err)
	}
	gotComment, found, err := store.LatestAnalysis(project.Path, "comment")
	if err != nil || !found || gotComment.ID != comment.ID {
		t.Fatalf("comment snapshot lookup: run=%+v found=%v err=%v", gotComment, found, err)
	}
	attemptID, err := store.StartAnalysisAttempt(project.Path, model.AnalysisAttempt{Mode: "full", Stage: "sdd", StandardsHash: "sdd-std", InputHash: "project-v1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateAnalysisAttempt(attemptID, "sdd-evidence", 2, 4); err != nil {
		t.Fatal(err)
	}
	if err := store.FinishAnalysisAttempt(attemptID, "failed", "Analyze 阶段失败 (error)", sdd.ID); err != nil {
		t.Fatal(err)
	}
	history, err := store.AnalysisAttempts(project.Path, 10)
	if err != nil || len(history) != 1 {
		t.Fatalf("history=%+v err=%v", history, err)
	}
	if history[0].Mode != "full" || history[0].Stage != "sdd-evidence" || history[0].Status != "failed" || history[0].Completed != 2 || history[0].RunID != sdd.ID {
		t.Fatalf("attempt did not retain stage outcome: %+v", history[0])
	}
	interruptedID, err := store.StartAnalysisAttempt(project.Path, model.AnalysisAttempt{Mode: "comment", Stage: "comment", InputHash: "source-v2"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`UPDATE analysis_attempts SET process_id = -1 WHERE attempt_id = ?`, interruptedID); err != nil {
		t.Fatal(err)
	}
	if err := store.RecoverInterruptedAnalysisAttempts(); err != nil {
		t.Fatal(err)
	}
	history, err = store.AnalysisAttempts(project.Path, 10)
	if err != nil || len(history) != 2 {
		t.Fatalf("history after recovery=%+v err=%v", history, err)
	}
	if history[0].Status != "interrupted" || history[0].ErrorSummary != "Analyze 进程异常退出" {
		t.Fatalf("abandoned attempt was not marked interrupted: %+v", history[0])
	}
}

func TestAnalysisRepairEventsStoreOnlyRedactedCommandStatus(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	project := model.Project{Language: "Go", Name: "sample", Path: "/tmp/sample"}
	if _, err := store.RegisterProject(project); err != nil {
		t.Fatal(err)
	}
	attemptID, err := store.StartAnalysisAttempt(project.Path, model.AnalysisAttempt{Mode: "sdd", Stage: "codegraphy"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RecordAnalysisRepairEvent(model.AnalysisRepairEvent{AttemptID: attemptID, Sequence: 1, Action: "index", Status: "failed", ExitCode: -1, ErrorSummary: "*fmt.wrapError"}); err != nil {
		t.Fatal(err)
	}
	var action, status, summary string
	var exitCode int
	if err := store.db.QueryRow(`SELECT action, status, exit_code, error_summary FROM analysis_repair_events WHERE attempt_id = ?`, attemptID).Scan(&action, &status, &exitCode, &summary); err != nil {
		t.Fatal(err)
	}
	if action != "index" || status != "failed" || exitCode != -1 || summary != "*fmt.wrapError" {
		t.Fatalf("repair event = (%q, %q, %d, %q)", action, status, exitCode, summary)
	}
	if err := store.RecordAnalysisRepairEvent(model.AnalysisRepairEvent{AttemptID: attemptID, Sequence: 2, Action: "rm -rf .", Status: "failed", ExitCode: -1}); err == nil {
		t.Fatal("accepted an action outside the repair allowlist")
	}
}
