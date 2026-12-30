// 测试范围：验证项目指南选择与读取 SQLite 快照的边界。
package app

import (
	"errors"
	"strings"
	"testing"

	"code-learning/internal/model"
)

type guideTopicReader struct {
	projects        []model.Project
	topicsByProject map[string][]model.Topic
	listedProject   string
}

func (reader *guideTopicReader) Get(string) (model.Topic, error) {
	return model.Topic{}, errors.New("unexpected topic lookup")
}

func (reader *guideTopicReader) Projects() ([]model.Project, error) {
	return reader.projects, nil
}

func (reader *guideTopicReader) ListAllByProject(name string) ([]model.Topic, error) {
	reader.listedProject = name
	return reader.topicsByProject[name], nil
}

type guideSnapshotReader struct {
	materials map[string][]model.LearningMaterialSnapshot
}

func (reader guideSnapshotReader) MaterialSnapshots(topicID, kind string) ([]model.LearningMaterialSnapshot, error) {
	return reader.materials[topicID+"/"+kind], nil
}

func TestLoadProjectGuideUsesExactIDBeforeProjectName(t *testing.T) {
	idProject := model.Project{ID: "orchestrator", Name: "id-target", Language: "Go"}
	nameProject := model.Project{ID: "P002", Name: "orchestrator", Language: "Python"}
	topic := model.Topic{ID: "T0001", Title: "ID target guide", OriginProject: idProject.Name}
	topics := &guideTopicReader{
		projects: []model.Project{idProject, nameProject},
		topicsByProject: map[string][]model.Topic{
			idProject.Name:   {topic},
			nameProject.Name: {{ID: "T0002", Title: "wrong project guide", OriginProject: nameProject.Name}},
		},
	}
	snapshots := guideSnapshotReader{materials: map[string][]model.LearningMaterialSnapshot{
		"T0001/guide": {{Kind: "guide", Position: 0, Path: "code-learning/topics/T0001/guide.md", Content: "guide from ID match"}},
		"T0002/guide": {{Kind: "guide", Position: 0, Path: "code-learning/topics/T0002/guide.md", Content: "guide from name match"}},
	}}
	reader := MaterialReader{Topics: topics, Snapshots: snapshots}

	materials, err := reader.LoadProjectGuide("orchestrator")
	if err != nil {
		t.Fatalf("LoadProjectGuide() error = %v", err)
	}
	if topics.listedProject != idProject.Name {
		t.Fatalf("topics queried for %q, want ID-matched project %q", topics.listedProject, idProject.Name)
	}
	if len(materials) != 1 || !strings.Contains(materials[0].Content, "# id-target 项目学习指南") || !strings.Contains(materials[0].Content, "guide from ID match") {
		t.Fatalf("guide did not use the ID-matched project: %+v", materials)
	}
}
