package judgegateway

import "testing"

func validConfig(url string) Config {
	return Config{
		Token:                  "gateway-test-bearer-token-123456",
		Judge0URL:              url,
		RedisURL:               "redis://127.0.0.1:6379/0",
		GoRuntime:              "go-fixture",
		JavaScriptRuntime:      "node-fixture",
		GoLanguageID:           60,
		JavaScriptLanguageID:   63,
		GoLanguageName:         "fixture-go",
		JavaScriptLanguageName: "fixture-js",
	}
}

func TestNewRestrictsPlaintextJudge0Endpoints(t *testing.T) {
	for _, endpoint := range []string{
		"https://judge.example.invalid",
		"http://judge0-server:2358",
		"http://localhost:2358",
		"http://127.0.0.1:2358",
	} {
		t.Run(endpoint, func(t *testing.T) {
			gateway, err := New(validConfig(endpoint))
			if err != nil {
				t.Fatalf("expected trusted endpoint to be accepted: %v", err)
			}
			_ = gateway.Close()
		})
	}

	for _, endpoint := range []string{
		"http://judge.example.invalid",
		"ftp://judge0-server:2358",
		"http://user:password@judge0-server:2358",
		"http://judge0-server:2358?token=secret",
		"http://judge0-server:2358#fragment",
	} {
		t.Run(endpoint, func(t *testing.T) {
			if _, err := New(validConfig(endpoint)); err == nil {
				t.Fatal("unsafe Judge0 endpoint accepted")
			}
		})
	}
}
