// 测试范围：按阶段查询 Analyze 数据，事务删除运行、执行记录、快照和检查点。
package sqlite

import (
	"path/filepath"
	"testing"

	"code-learning/internal/model"
)

func TestAnalysisRunsByStageAndDeleteAnalysisRuns(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	project := model.Project{Language: "Go", Name: "sample", Path: "/tmp/sample"}
	if _, err := store.RegisterProject(project); err != nil {
		t.Fatal(err)
	}
	sddRun, err := store.SaveAnalysisRun(model.AnalysisRun{ProjectPath: project.Path, Stage: "sdd", Language: "Go", StandardsHash: "std", InputHash: "in", Artifacts: []model.AnalysisArtifact{{Path: "Documents/SDD/README.md", Kind: "sdd", Before: "", After: "# 导读", AfterHash: "a"}}})
	if err != nil {
		t.Fatal(err)
	}
	commentRun, err := store.SaveAnalysisRun(model.AnalysisRun{ProjectPath: project.Path, Stage: "comment", Language: "Go", StandardsHash: "std", InputHash: "in", Artifacts: []model.AnalysisArtifact{{Path: "main.go", Kind: "source", Before: "before", After: "after", BeforeHash: "b", AfterHash: "a"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveAnalysisRun(model.AnalysisRun{ProjectPath: project.Path, Stage: "full", Language: "Go", StandardsHash: "std", InputHash: "in"}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveAnalysisCheckpoint(project.Path, "std", model.AnalysisCheckpoint{Stage: "sdd", UnitKey: "docs", InputHash: "in", Content: "x", ContentHash: "h"}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveAnalysisCheckpoint(project.Path, "std", model.AnalysisCheckpoint{Stage: "source", UnitKey: "main.go", InputHash: "in", Content: "y", ContentHash: "h"}); err != nil {
		t.Fatal(err)
	}
	attemptID, err := store.StartAnalysisAttempt(project.Path, model.AnalysisAttempt{Mode: "comment", Stage: "source"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.FinishAnalysisAttempt(attemptID, "succeeded", "", commentRun.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordAnalysisRepairEvent(model.AnalysisRepairEvent{AttemptID: attemptID, Sequence: 1, Action: "index", Status: "completed"}); err != nil {
		t.Fatal(err)
	}
	sddAttemptID, err := store.StartAnalysisAttempt(project.Path, model.AnalysisAttempt{Mode: "sdd", Stage: "sdd-evidence"})
	if err != nil {
		t.Fatal(err)
	}
	fullAttemptID, err := store.StartAnalysisAttempt(project.Path, model.AnalysisAttempt{Mode: "full", Stage: "comment"})
	if err != nil {
		t.Fatal(err)
	}

	runs, err := store.AnalysisRunsByStage(project.Path, []string{"sdd", "comment", "full"})
	if err != nil || len(runs) != 3 {
		t.Fatalf("runs=%d err=%v, want 3", len(runs), err)
	}
	if runs[0].ID != sddRun.ID || runs[1].ID != commentRun.ID || runs[0].ID >= runs[1].ID {
		t.Fatalf("runs not ascending: %+v", runs)
	}
	if len(runs[1].Artifacts) != 1 || runs[1].Artifacts[0].Before != "before" {
		t.Fatalf("artifacts missing: %+v", runs[1])
	}
	commentOnly, err := store.AnalysisRunsByStage(project.Path, []string{"comment"})
	if err != nil || len(commentOnly) != 1 || commentOnly[0].ID != commentRun.ID {
		t.Fatalf("comment filter: %+v %v", commentOnly, err)
	}

	deleted, attemptsDeleted, err := store.DeleteAnalysisRuns(project.Path, []string{"comment"})
	if err != nil || deleted != 1 || attemptsDeleted != 1 {
		t.Fatalf("runsDeleted=%d attemptsDeleted=%d err=%v, want 1 each", deleted, attemptsDeleted, err)
	}
	remaining, err := store.AnalysisRunsByStage(project.Path, []string{"sdd", "comment", "full"})
	if err != nil || len(remaining) != 2 {
		t.Fatalf("remaining=%d err=%v, want 2", len(remaining), err)
	}
	checkpoints, err := store.AnalysisCheckpoints(project.Path, "std")
	if err != nil || len(checkpoints) != 1 || checkpoints[0].Stage != "sdd" {
		t.Fatalf("checkpoints=%+v err=%v, want only sdd checkpoint kept", checkpoints, err)
	}
	var deletedAttempt, keptSDDAttempt, keptFullAttempt, repairEvents int
	if err := store.db.QueryRow(`SELECT count(*) FROM analysis_attempts WHERE attempt_id = ?`, attemptID).Scan(&deletedAttempt); err != nil || deletedAttempt != 0 {
		t.Fatalf("comment attempt not deleted: %d %v", deletedAttempt, err)
	}
	if err := store.db.QueryRow(`SELECT count(*) FROM analysis_attempts WHERE attempt_id = ?`, sddAttemptID).Scan(&keptSDDAttempt); err != nil || keptSDDAttempt != 1 {
		t.Fatalf("sdd attempt should remain: %d %v", keptSDDAttempt, err)
	}
	if err := store.db.QueryRow(`SELECT count(*) FROM analysis_attempts WHERE attempt_id = ?`, fullAttemptID).Scan(&keptFullAttempt); err != nil || keptFullAttempt != 1 {
		t.Fatalf("full attempt should remain until all cleanup: %d %v", keptFullAttempt, err)
	}
	if err := store.db.QueryRow(`SELECT count(*) FROM analysis_repair_events WHERE attempt_id = ?`, attemptID).Scan(&repairEvents); err != nil || repairEvents != 0 {
		t.Fatalf("repair events not cascaded: %d %v", repairEvents, err)
	}
	var artifacts int
	if err := store.db.QueryRow(`SELECT count(*) FROM analysis_artifacts WHERE run_id = ?`, commentRun.ID).Scan(&artifacts); err != nil || artifacts != 0 {
		t.Fatalf("artifacts not cascaded: %d %v", artifacts, err)
	}

	deleted, attemptsDeleted, err = store.DeleteAnalysisRuns(project.Path, []string{"sdd", "comment", "full"})
	if err != nil || deleted != 2 || attemptsDeleted != 2 {
		t.Fatalf("all runsDeleted=%d attemptsDeleted=%d err=%v, want 2 each", deleted, attemptsDeleted, err)
	}
	checkpoints, err = store.AnalysisCheckpoints(project.Path, "std")
	if err != nil || len(checkpoints) != 0 {
		t.Fatalf("checkpoints=%+v err=%v, want empty", checkpoints, err)
	}
	if err := store.db.QueryRow(`SELECT count(*) FROM projects WHERE name = ?`, project.Name).Scan(&keptSDDAttempt); err != nil || keptSDDAttempt != 1 {
		t.Fatalf("project registration not retained: %d %v", keptSDDAttempt, err)
	}
}

// TestLearnAndAnalyzeCleanKeepEachOthersSQLiteData 验证两类清理只删除各自的数据。
func TestLearnAndAnalyzeCleanKeepEachOthersSQLiteData(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	project, err := store.RegisterProject(model.Project{Language: "Go", Name: "sample", Path: "/tmp/sample"})
	if err != nil {
		t.Fatal(err)
	}
	topic, err := store.AddTopicWithMaterials(model.Topic{SchemaVersion: 2, Title: "Topic", OriginProject: project.Name}, []model.LearningMaterialSnapshot{{Kind: "guide", Path: "code-learning/topics/T0001/guide.md", Content: "guide"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetDefaultProject(project.Name); err != nil {
		t.Fatal(err)
	}
	run, err := store.SaveAnalysisRun(model.AnalysisRun{ProjectPath: project.Path, ProjectName: project.Name, Stage: "sdd", Language: "Go", StandardsHash: "std", InputHash: "input", Artifacts: []model.AnalysisArtifact{{Path: "Documents/SDD/README.md", Kind: "sdd", After: "doc"}}})
	if err != nil {
		t.Fatal(err)
	}
	attemptID, err := store.StartAnalysisAttempt(project.Path, model.AnalysisAttempt{Mode: "sdd", Stage: "sdd"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.FinishAnalysisAttempt(attemptID, "succeeded", "", run.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveAnalysisCheckpoint(project.Path, "std", model.AnalysisCheckpoint{Stage: "sdd", UnitKey: "docs", InputHash: "in", Content: "checkpoint", ContentHash: "hash"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DeleteLearningData(project.Name); err != nil {
		t.Fatal(err)
	}
	projects, err := store.Projects()
	if err != nil || len(projects) != 1 || projects[0].ID != project.ID {
		t.Fatalf("learn-clean removed project: projects=%+v err=%v", projects, err)
	}
	if defaultProject, err := store.DefaultProject(); err != nil || defaultProject != project.Name {
		t.Fatalf("learn-clean changed default project: %q %v", defaultProject, err)
	}
	if topics, err := store.ListAll(); err != nil || len(topics) != 0 {
		t.Fatalf("learn-clean retained topics: %+v %v", topics, err)
	}
	var materialCount int
	if err := store.db.QueryRow(`SELECT count(*) FROM learning_materials`).Scan(&materialCount); err != nil || materialCount != 0 {
		t.Fatalf("learn-clean retained material snapshots: %d %v", materialCount, err)
	}
	if runs, err := store.AnalysisRunsByStage(project.Path, []string{"sdd"}); err != nil || len(runs) != 1 || runs[0].ID != run.ID {
		t.Fatalf("learn-clean removed Analyze run: %+v %v", runs, err)
	}
	topic, err = store.AddTopicWithMaterials(model.Topic{SchemaVersion: 2, Title: "Topic after clean", OriginProject: project.Name}, []model.LearningMaterialSnapshot{{Kind: "guide", Path: "code-learning/topics/T0002/guide.md", Content: "guide after clean"}})
	if err != nil {
		t.Fatal(err)
	}

	runsDeleted, attemptsDeleted, err := store.DeleteAnalysisRuns(project.Path, []string{"sdd"})
	if err != nil || runsDeleted != 1 || attemptsDeleted != 1 {
		t.Fatalf("analyze-clean counts = runs:%d attempts:%d err:%v", runsDeleted, attemptsDeleted, err)
	}
	projects, err = store.Projects()
	if err != nil || len(projects) != 1 || projects[0].ID != project.ID {
		t.Fatalf("analyze-clean removed project: projects=%+v err=%v", projects, err)
	}
	if defaultProject, err := store.DefaultProject(); err != nil || defaultProject != project.Name {
		t.Fatalf("analyze-clean changed default project: %q %v", defaultProject, err)
	}
	if topics, err := store.ListAll(); err != nil || len(topics) != 1 || topics[0].Title != topic.Title {
		t.Fatalf("analyze-clean changed topics: %+v %v", topics, err)
	}
	topicID, err := parseID(topic.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow(`SELECT count(*) FROM learning_materials WHERE topic_id = ?`, topicID).Scan(&materialCount); err != nil || materialCount != 1 {
		t.Fatalf("analyze-clean changed learning materials: %d %v", materialCount, err)
	}
}
