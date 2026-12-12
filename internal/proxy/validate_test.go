package proxy

import "testing"

func TestValidateRejectsTraversalNames(t *testing.T) {
	svc := NewService(t.TempDir())
	for _, name := range []string{"../evil", "../../etc/nginx/nginx", "a/b", ".hidden", "UPPER", "with space", ""} {
		b := Binding{Name: name, Domain: "app.example.com", UpstreamHost: "127.0.0.1", UpstreamPort: 8080}
		if err := svc.Validate(b); err == nil {
			t.Errorf("name %q should be refused", name)
		}
	}
	if err := svc.Validate(Binding{Name: "app-one", Domain: "app.example.com", UpstreamHost: "127.0.0.1", UpstreamPort: 8080}); err != nil {
		t.Fatalf("valid name refused: %v", err)
	}
}
