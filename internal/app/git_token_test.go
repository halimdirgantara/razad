package app

import "testing"

func TestGitTokenRequiresOperatorCheck(t *testing.T) {
	svc, _ := setupUploadTest(t)
	svc.SetGitToken("ghp_secret")

	if svc.mayUseGitToken("member") {
		t.Fatal("token allowed without an operator check")
	}
	svc.SetOperatorCheck(func(userID string) bool { return userID == "operator" })
	if svc.mayUseGitToken("member") {
		t.Fatal("token allowed for a non-operator")
	}
	if !svc.mayUseGitToken("operator") {
		t.Fatal("token denied to an operator")
	}
	if len(svc.gitTokenEnv()) != 3 {
		t.Fatalf("token env = %v", svc.gitTokenEnv())
	}
}

func TestCreateRejectsInvalidGitURL(t *testing.T) {
	svc, _ := setupUploadTest(t)
	_, err := svc.Create(testUserID, "", CreateAppRequest{
		ProjectID: testProjectID, Name: "bad-url", GitURL: "ftp://example.test/repo",
	})
	if err != ErrInvalidGitURL {
		t.Fatalf("Create error = %v, want ErrInvalidGitURL", err)
	}
}

func TestCreateRejectsLocalGitURLWithoutTestOptIn(t *testing.T) {
	svc, _ := setupUploadTest(t)
	_, err := svc.Create(testUserID, "", CreateAppRequest{
		ProjectID: testProjectID, Name: "local-url", GitURL: "file:///tmp/repo",
	})
	if err != ErrInvalidGitURL {
		t.Fatalf("Create error = %v, want ErrInvalidGitURL", err)
	}
}
