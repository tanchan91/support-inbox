package mailparse

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

const own = "support@example.com"

// raw joins header and body lines the way they arrive on the wire.
func raw(lines ...string) []byte {
	return []byte(strings.Join(lines, "\r\n"))
}

// simple is a plain email with extra header lines added.
func simple(body string, headers ...string) []byte {
	lines := append([]string{"From: a@example.com", "Message-ID: <1@x>"}, headers...)
	return raw(append(lines, "", body)...)
}

func parse(t *testing.T, data []byte) Email {
	t.Helper()
	e, err := Parse(data, own)
	if err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	return e
}

func TestPlain(t *testing.T) {
	e := parse(t, raw(
		"From: =?utf-8?B?"+base64.StdEncoding.EncodeToString([]byte("Nguyễn Văn An"))+"?= <an@example.com>",
		"Subject: =?utf-8?Q?H=E1=BB=8Fi_v=E1=BB=81_=C4=91=C6=A1n?=",
		"Message-ID: <abc@mail.example.com>",
		"Content-Type: text/plain; charset=utf-8",
		"", "Xin chào\r\nĐơn của tôi đâu?", "",
	))
	want := Email{
		MessageID: "<abc@mail.example.com>", FromEmail: "an@example.com", FromName: "Nguyễn Văn An",
		Subject: "Hỏi về đơn", Body: "Xin chào\nĐơn của tôi đâu?",
	}
	if e != want {
		t.Fatalf("%+q", e)
	}
}

func TestBodies(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		want string
	}{
		{"quoted-printable", simple("Xin ch=C3=A0o, d=C3=B2ng n=C3=A0y r=E1=BA=A5t=\r\n d=C3=A0i",
			"Content-Type: text/plain; charset=utf-8", "Content-Transfer-Encoding: quoted-printable"),
			"Xin chào, dòng này rất dài"},
		{"base64", simple(base64.StdEncoding.EncodeToString([]byte("Chào bạn")),
			"Content-Type: text/plain; charset=utf-8", "Content-Transfer-Encoding: base64"), "Chào bạn"},
		{"iso-8859-1", simple("caf\xe9", "Content-Type: text/plain; charset=iso-8859-1"), "café"},
		// windows-1258 writes tone marks as separate combining characters.
		{"windows-1258", simple("Ch\xe0o \xf0\xe2y", "Content-Type: text/plain; charset=windows-1258"), "Chào đây"},
		{"unknown charset", simple("hello", "Content-Type: text/plain; charset=klingon"), "hello"},
		{"unknown encoding", simple("hello", "Content-Transfer-Encoding: x-uuencode"), "hello"},
		{"invalid utf-8 and NUL", simple("a\xff\x00b"), "a�b"},
		{"HTML only", simple("<html><head><title>t</title><style>p{}</style></head><body>"+
			"<script>alert(1)</script><p>Xin   chào &amp;\r\ntạm biệt</p><div>Dòng hai<br>Dòng ba</div></body></html>",
			"Content-Type: text/html; charset=utf-8"), "Xin chào & tạm biệt\n\nDòng hai\nDòng ba"},
		{"multipart prefers plain", simple(
			"--b\r\nContent-Type: text/html\r\n\r\n<p>html</p>\r\n--b\r\nContent-Type: text/plain\r\n\r\nplain\r\n--b--",
			"Content-Type: multipart/alternative; boundary=b"), "plain"},
		{"attachments", simple(
			"--m\r\nContent-Type: multipart/alternative; boundary=a\r\n\r\n--a\r\nContent-Type: text/plain\r\n\r\nxem ảnh\r\n--a--\r\n"+
				"--m\r\nContent-Type: image/png\r\n\r\nxx\r\n--m\r\nContent-Type: text/plain\r\nContent-Disposition: attachment; filename=a.txt\r\n\r\nsecret\r\n--m--",
			"Content-Type: multipart/mixed; boundary=m"), "xem ảnh\n\n[Có 2 tệp đính kèm, chưa hỗ trợ xem]"},
		{"only an attachment", simple("xx", "Content-Type: application/pdf"), "[Có 1 tệp đính kèm, chưa hỗ trợ xem]"},
		{"truncated multipart", simple("--b\r\nContent-Type: text/plain\r\n\r\npartial",
			"Content-Type: multipart/mixed; boundary=b"), "partial"},
		{"no headers about the content", raw("From: a@example.com", "", "hi"), "hi"},
		{"quoted reply cut", simple("Cảm ơn bạn!\r\n\r\nOn Fri, Jan 1, 2027 Hỗ trợ <support@example.com> wrote:\r\n" +
			"> -- Trả lời phía trên dòng này --\r\n>\r\n> Chào bạn"), "Cảm ơn bạn!"},
		{"quote prefix before the marker", simple("Đồng ý\r\n\r\nVào 1/1, Hỗ trợ đã viết:\r\n\r\n>  \r\n> -- Trả lời phía trên dòng này --\r\n> x"), "Đồng ý"},
		{"quoted reply in HTML", simple("<div>Vâng ạ</div><div>On Fri, Hỗ trợ wrote:</div>"+
			"<blockquote><p>-- Trả lời phía trên dòng này --</p><p>Chào</p></blockquote>", "Content-Type: text/html"), "Vâng ạ"},
		{"marker in quoted-printable", simple("ok\r\n> -- Tr=E1=BA=A3 l=E1=BB=9Di ph=C3=ADa tr=C3=AAn d=C3=B2ng n=C3=A0y --",
			"Content-Type: text/plain; charset=utf-8", "Content-Transfer-Encoding: quoted-printable"), "ok"},
		{"no marker keeps quotes", simple("> a quote I wrote\r\nmy answer"), "> a quote I wrote\nmy answer"},
	}
	for _, tt := range tests {
		e, err := Parse(tt.data, own)
		if err != nil {
			t.Errorf("%s: %v", tt.name, err)
			continue
		}
		got := e.Body
		if tt.name == "windows-1258" { // compare without caring how the accents are composed
			got = strings.ReplaceAll(got, "a\u0300", "à")
		}
		if got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestRejected(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		want error
	}{
		{"auto submitted", simple("x", "Auto-Submitted: auto-replied"), ErrIgnored},
		{"bulk", simple("x", "Precedence: Bulk"), ErrIgnored},
		{"junk", simple("x", "Precedence: junk"), ErrIgnored},
		{"mailing list", simple("x", "Precedence: list"), ErrIgnored},
		{"our own address", raw("From: Hỗ trợ <SUPPORT@example.com>", "", "x"), ErrIgnored},
		{"mailer daemon", raw("From: Mail Delivery <MAILER-DAEMON@mx.test>", "", "x"), ErrIgnored},
		{"bare mailer daemon", raw("From: MAILER-DAEMON", "", "x"), ErrIgnored},
		{"postmaster", raw("From: postmaster@mx.test", "", "x"), ErrIgnored},
		{"empty", nil, ErrInvalid},
		{"garbage", []byte("\x00\x01\x02 not an email"), ErrInvalid},
		{"no From", raw("Subject: x", "", "x"), ErrInvalid},
		{"two senders", raw("From: a@x.test, b@x.test", "", "x"), ErrInvalid},
		{"huge header", []byte("X: " + strings.Repeat("a", 2<<20)), ErrInvalid},
		{"no content", simple("   \r\n  "), ErrEmpty},
		{"only quoted text", simple("> -- Trả lời phía trên dòng này --\r\n> old"), ErrEmpty},
		{"multipart without boundary", simple("x", "Content-Type: multipart/mixed"), ErrEmpty},
	}
	for _, tt := range tests {
		if _, err := Parse(tt.data, own); !errors.Is(err, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, err, tt.want)
		}
	}
	parse(t, simple("x", "Auto-Submitted: no"))
}

func TestMessageIDFallback(t *testing.T) {
	without := raw("From: a@example.com", "", "x")
	id := parse(t, without).MessageID
	// The same email delivered twice must get the same id.
	if !strings.HasPrefix(id, "sha256:") || parse(t, without).MessageID != id {
		t.Fatalf("id %q", id)
	}
	long := raw("From: a@example.com", "Message-ID: <"+strings.Repeat("a", 250)+"@x>", "", "x")
	if got := parse(t, long).MessageID; !strings.HasPrefix(got, "sha256:") {
		t.Fatalf("id %q", got)
	}
}

func TestLimits(t *testing.T) {
	e := parse(t, raw(
		"From: "+strings.Repeat("n", 300)+" <a@example.com>",
		"Subject: "+strings.Repeat("ớ", 300),
		"Content-Type: text/plain; charset=utf-8",
		"", strings.Repeat("ả", 20000),
	))
	if utf8.RuneCountInString(e.FromName) != 120 || utf8.RuneCountInString(e.Subject) != 200 || utf8.RuneCountInString(e.Body) != 10000 {
		t.Fatalf("name %d, subject %d, body %d", utf8.RuneCountInString(e.FromName),
			utf8.RuneCountInString(e.Subject), utf8.RuneCountInString(e.Body))
	}
	if got := parse(t, raw("From: lan@example.com", "", "x")).FromName; got != "lan" {
		t.Fatalf("name %q", got)
	}
	// The attachment note must still fit inside the limit.
	big := simple("--b\r\n\r\n"+strings.Repeat("a", 20000)+"\r\n--b\r\nContent-Type: a/b\r\n\r\nx\r\n--b--", "Content-Type: multipart/mixed; boundary=b")
	if body := parse(t, big).Body; utf8.RuneCountInString(body) != 10000 || !strings.HasSuffix(body, "chưa hỗ trợ xem]") {
		t.Fatalf("body %d", utf8.RuneCountInString(body))
	}
}

func TestHostileStructure(t *testing.T) {
	var deep strings.Builder
	deep.WriteString("From: a@example.com\r\nContent-Type: multipart/mixed; boundary=b0\r\n\r\n")
	for i := 1; deep.Len() < 900<<10; i++ {
		n := strings.Repeat("x", 1+i%5)
		deep.WriteString("--b" + strings.Repeat("x", (i-1)%5) + "\r\nContent-Type: multipart/mixed; boundary=b" + n + "\r\n\r\n")
	}
	wide := simple(strings.Repeat("--b\r\n\r\npart\r\n", 50000)+"--b--", "Content-Type: multipart/mixed; boundary=b")
	for _, data := range [][]byte{[]byte(deep.String()), wide, simple(strings.Repeat("<div>", 150000), "Content-Type: text/html")} {
		// Only finishing quickly and without a panic matters here.
		_, _ = Parse(data, own)
	}
	if got := strings.Count(parse(t, wide).Body, "part"); got > maxParts {
		t.Fatalf("read %d parts", got)
	}
}

func FuzzParse(f *testing.F) {
	f.Add(simple("xin chào", "Content-Type: text/plain; charset=windows-1258"))
	f.Add(simple("--b\r\nContent-Type: text/html\r\nContent-Transfer-Encoding: base64\r\n\r\nPHA+aGk8L3A+\r\n--b--",
		"Content-Type: multipart/alternative; boundary=b"))
	f.Add(raw("From: =?x?Q?a?= <a@b>", "Subject: =?utf-8?B?!!!?=", "", "> -- Trả lời phía trên dòng này --"))
	f.Fuzz(func(t *testing.T, data []byte) {
		e, err := Parse(data, own)
		if err != nil {
			return
		}
		for _, s := range []string{e.MessageID, e.FromName, e.Subject, e.Body} {
			if !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
				t.Fatalf("unsafe value %q", s)
			}
		}
		if utf8.RuneCountInString(e.Body) > maxBodyRunes || utf8.RuneCountInString(e.Subject) > maxSubjectRunes {
			t.Fatal("over the limit")
		}
	})
}
