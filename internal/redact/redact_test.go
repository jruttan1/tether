package redact

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

const random = "a1B2c3D4e5F6g7H8i9J0k1L2m3N4o5P6q7R8s9T0"

func fake(prefix string, n int) string {
	return prefix + strings.Repeat(random, n/len(random)+1)[:n]
}

func pem(edge string) string {
	return "-----" + edge + " RSA PRIVATE" + " KEY-----"
}

func TestText(t *testing.T) {
	jwt := fake("ey"+"J", 20) + "." + fake("ey"+"J", 30) + "." + fake("", 40)
	body := fake("", 64)
	tests := []struct{ name, in, want string }{
		{"github", "use " + fake("gh"+"p_", 36) + " now", "use [REDACTED] now"},
		{"github stateless", fake("gh"+"s_", 36) + "." + fake("", 200) + "." + fake("", 60), "[REDACTED]"},
		{"anthropic", fake("sk"+"-ant-api03-", 95), "[REDACTED]"},
		{"stripe", fake("sk"+"_live_", 24), "[REDACTED]"},
		{"aws id", "AK" + "IA" + strings.Repeat("AB", 8), "[REDACTED]"},
		{"jwt", jwt, "[REDACTED]"},
		{"after escaped newline", `a\n` + fake("gh"+"p_", 36), `a\n[REDACTED]`},
		{"after colour code", "\x1b[32m" + fake("gh"+"p_", 36) + "\x1b[0m", "\x1b[32m[REDACTED]\x1b[0m"},
		{"webhook", "https://hooks.slack.com/services/" + fake("T0/B0/", 24), "https://hooks.slack.com/services/[REDACTED]"},
		{"telegram", "bot 123456789:" + fake("AA", 33), "bot [REDACTED]"},
		{"private key", "a\n" + pem("BEGIN") + "\n" + body + "\n" + body + "\nabc=\n" + pem("END") + "\nb", "a\n[REDACTED]\nb"},
		{"escaped private key", `"` + pem("BEGIN") + `\n` + body + `\nabc=\n` + pem("END") + `\n"`, `"[REDACTED]\n"`},
		{"numbered private key", "1\t" + pem("BEGIN") + "\n     2\t" + body + "\n     3\t" + pem("END"), "1\t[REDACTED]"},
		{"cut off private key", pem("BEGIN") + "\n" + body + "\n" + body + "\n\nand more", "[REDACTED]\n\nand more"},
		{"url password", "postgres://app:p@ss1@db:5432/x", "postgres://app:[REDACTED]@db:5432/x"},
		{"url without user", "redis://:hunter2@db", "redis://:[REDACTED]@db"},
		{"curl user", "curl -s -u me:hunter2 https://x.test", "curl -s -u me:[REDACTED] https://x.test"},
		{"bearer", "Bearer " + random, "Bearer [REDACTED]"},
		{"basic", "Authorization: Basic bWU6aHVudGVy", "Authorization: Basic [REDACTED]"},
		{"cookie", "curl -H 'Cookie: sid=abc; b=2' x", "curl -H 'Cookie: [REDACTED]' x"},
		{"env", "export DB_PASSWORD=hunter&two\nPORT=80", "export DB_PASSWORD=[REDACTED]\nPORT=80"},
		{"env quoted", `SESSION_SECRET="correct horse"`, `SESSION_SECRET="[REDACTED]"`},
		{"env key", "OPENAI_KEY=" + random, "OPENAI_KEY=[REDACTED]"},
		{"env escaped", `A=1\nMY_TOKEN=abcdef\nB=2`, `A=1\nMY_TOKEN=[REDACTED]\nB=2`},
		{"env already done", "MY_TOKEN=[REDACTED]", "MY_TOKEN=[REDACTED]"},
		{"code", `const apiKey: string = "` + random + `"`, `const apiKey: string = "[REDACTED]"`},
		{"quoted password", `password: 'hunter'`, `password: '[REDACTED]'`},
		{"nested json", `{\"password\": \"hunter\", \"a\": 1}`, `{\"password\": \"[REDACTED]\", \"a\": 1}`},
		{"yaml", "  client_secret: " + random, "  client_secret: [REDACTED]"},
		{"query string", "?access_token=" + random + "&x=1", "?access_token=[REDACTED]&x=1"},
		{"flag", "login --password hunter2 --verbose", "login --password [REDACTED] --verbose"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Text(tt.in)
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
			if again := Text(got); again != got {
				t.Errorf("second pass changed it to %q", again)
			}
		})
	}
}

func TestKnownFormats(t *testing.T) {
	formats := []struct {
		prefix string
		length int
	}{
		{"github" + "_pat_", 82}, {"gl" + "pat-", 20}, {"AI" + "za", 35}, {"GOC" + "SPX-", 28}, {"ya" + "29.", 60},
		{"xox" + "b-", 40}, {"rk" + "_test_", 24}, {"wh" + "sec_", 32}, {"SG" + "." + random[:22] + ".", 43},
		{"np" + "m_", 36}, {"h" + "f_", 34}, {"gs" + "k_", 52}, {"nt" + "n_", 46}, {"sb" + "p_", 40},
		{"sb" + "_secret_", 31}, {"vc" + "p_", 56}, {"re" + "_abcd1234_", 24}, {"py" + "pi-", 80},
		{"li" + "n_api_", 40}, {"xa" + "i-", 80}, {"pp" + "lx-", 48}, {"r" + "8_", 37}, {"hv" + "s.", 90},
		{"sk" + "-proj-", 80},
	}
	for _, format := range formats {
		if got := Text("x " + fake(format.prefix, format.length) + " y"); got != "x [REDACTED] y" {
			t.Errorf("%s: got %q", format.prefix, got)
		}
	}
}

func TestKeeps(t *testing.T) {
	for _, s := range []string{
		"commit 0904ede1c2b3a49586772635445362718a9b0c1d",
		"sha256:9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
		"123e4567-e89b-42d3-a456-426614174000",
		"toolu_01A2b3C4d5E6f7G8h9J0k1L2",
		"integrity sha512-" + random + random + "==",
		"token := parser.Next()",
		"token = next2(input)",
		"password: string",
		"input_tokens: 48211, max_tokens=4096",
		"PWD=/Users/someone/dev",
		"MY_TOKEN=$OTHER_TOKEN",
		"MY_TOKEN=$(pass show token)",
		"API_KEY=<your-api-key-1>",
		"http://localhost:3000/a@b",
		"sk-loading-spinner-wrapper",
		"the bearer of authentication-information",
		"docker run -u 1000:1000 image",
		strings.Repeat("token", 300),
		`grep "` + pem("BEGIN") + `" *.pem`,
	} {
		if got := Text(s); got != s {
			t.Errorf("changed %q to %q", s, got)
		}
	}
}

func TestJSON(t *testing.T) {
	key := fake("gh"+"p_", 36)
	body := fake("", 64)
	tests := []struct{ name, in, want string }{
		{"untouched bytes", ` {"n":12345678901234567890, "s":"\u003c\/é"} `, ` {"n":12345678901234567890, "s":"\u003c\/é"} `},
		{"message", `{"uuid":"123e4567-e89b-42d3-a456-426614174000","content":"a\n` + key + `\nb"}`, `{"uuid":"123e4567-e89b-42d3-a456-426614174000","content":"a\n[REDACTED]\nb"}`},
		{"escaped key", `{"s":"\u0067` + key[1:] + `"}`, `{"s":"[REDACTED]"}`},
		{"by field name", `{"password":"a\"b c","dbPassword" : "a\"bc","token":"` + random + `","tokens":5}`, `{"password":"a\"b c","dbPassword" : "[REDACTED]","token":"[REDACTED]","tokens":5}`},
		{"headers", `{"Authorization":"Basic bWU6aHVudGVy","Cookie":"sid=abcdef"}`, `{"Authorization":"[REDACTED]","Cookie":"[REDACTED]"}`},
		{"json inside json", `{"s":"{\"password\":\"hunter\"}"}`, `{"s":"{\"password\":\"[REDACTED]\"}"}`},
		{"field name", `{"` + key + `":1}`, `{"[REDACTED]":1}`},
		{"key split over lines", `["+` + pem("BEGIN") + `","+` + body + `","+abc=","+` + pem("END") + `","+next"]`, `["+` + pem("BEGIN") + `","[REDACTED]","[REDACTED]","[REDACTED]","+next"]`},
		{"broken line", `{"s":"x\n` + key + `","t":"cut`, `{"s":"x\n[REDACTED]","t":"cut`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := string(JSON([]byte(tt.in))); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

func FuzzJSON(f *testing.F) {
	f.Add(`{"password":"hunter2","a":["` + fake("gh"+"p_", 36) + `",1,null]}`)
	f.Add(`["` + pem("BEGIN") + `","` + random + `"]`)
	f.Add(`"MY_TOKEN=\"abc\\\"def\" https://a:b@c"`)
	f.Fuzz(func(t *testing.T, in string) {
		out := JSON([]byte(in))
		if !json.Valid([]byte(in)) {
			return
		}
		var before, after any
		if json.Unmarshal([]byte(in), &before) != nil {
			return
		}
		if err := json.Unmarshal(out, &after); err != nil {
			t.Fatalf("%q became invalid: %v", in, err)
		}
		if reflect.TypeOf(before) != reflect.TypeOf(after) {
			t.Errorf("%q changed type", in)
		}
	})
}
