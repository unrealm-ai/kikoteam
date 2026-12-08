package service

import (
	"bytes"
	"path"
	"testing"
)

func TestScopedGeneratedFilesFollowExecutingSession(t *testing.T) {
	root := t.TempDir()
	w, agent, space, task, sessionA, sessionB, artifact := NewID(), NewID(), NewID(), NewID(), NewID(), NewID(), NewID()
	legacy, first, second := []byte("legacy output"), []byte("first execution"), []byte("second execution")
	for _, scope := range []struct {
		session string
		data    []byte
	}{{"", legacy}, {sessionA, first}, {sessionB, second}} {
		if err := MaterializeImage(root, w, agent, "", space, task, artifact, scope.data, scope.session); err != nil {
			t.Fatal(err)
		}
		if err := MaterializeVideo(root, w, agent, "", space, task, artifact, scope.data, scope.session); err != nil {
			t.Fatal(err)
		}
		if _, err := MaterializeScopedTaskArtifact(root, w, agent, "", space, task, artifact, "report.txt", scope.data, scope.session); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{
		path.Join("outputs/images", artifact+".png"), path.Join("outputs/videos", artifact+".mp4"),
		path.Join("inputs/task-artifacts", artifact, "report.txt"),
	} {
		for _, want := range []struct {
			session string
			data    []byte
		}{{"", legacy}, {sessionA, first}, {sessionB, second}} {
			got, err := ReadWorkFile(root, w, agent, "", space, task, p, want.session)
			if err != nil || !bytes.Equal(got, want.data) {
				t.Fatalf("project %q path %q = %q, %v, want %q", want.session, p, got, err, want.data)
			}
		}
	}
}
