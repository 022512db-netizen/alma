//go:build contract

package contract

// ctMailCorpus is the B15 parsing corpus: each message is delivered to the
// mock INBOX and ingested by the server under test. The expected rows were
// taken from Node's mailparser (contract.sh node) and pinned in
// ct_email_b15_test.go; Go must produce the same rows, whether it parses the
// message itself or hands it to Node (server-go/PLAN.md "B15 design").
var ctMailCorpus = []struct{ name, raw string }{
	{"plain-ascii", `From: Alice Example <alice@example.invalid>
To: bob@example.invalid, "Carol C." <carol@example.invalid>
Cc: Dan <dan@example.invalid>
Subject: Plain hello
Date: Tue, 03 Feb 2026 10:11:12 +0000
Message-ID: <plain-1@example.invalid>
MIME-Version: 1.0
Content-Type: text/plain; charset=us-ascii

Hello Bob,

  this is   a plain   message.
Bye.
`},
	{"utf8-qp", `From: =?UTF-8?B?5byg5LiJ?= <zhang@example.invalid>
To: bob@example.invalid
Subject: =?UTF-8?Q?Caf=C3=A9_menu?= and more
Date: Wed, 4 Feb 2026 08:00:00 +0800
Message-ID: <utf8-qp@example.invalid>
MIME-Version: 1.0
Content-Type: text/plain; charset=utf-8
Content-Transfer-Encoding: quoted-printable

Caf=C3=A9 au lait =E2=80=94 soft line=
 break here.
Second line.
`},
	{"alternative", `From: "Doe, John" <john@example.invalid>
To: Bob <bob@example.invalid>
Subject: Alternative parts
Date: Thu, 05 Feb 2026 12:00:00 -0500
Message-ID: <alt-1@example.invalid>
MIME-Version: 1.0
Content-Type: multipart/alternative; boundary="b1"

--b1
Content-Type: text/plain; charset=utf-8
Content-Transfer-Encoding: 8bit

Plain side — with UTF-8.
--b1
Content-Type: text/html; charset=utf-8
Content-Transfer-Encoding: base64

PGh0bWw+PGJvZHk+PHA+SFRNTCBzaWRlIOKAlCB3aXRoIFVURi04LjwvcD48L2JvZHk+PC9odG1s
Pg==
--b1--
`},
	{"mixed-attachment", `From: alice@example.invalid
To: bob@example.invalid
Subject: Report attached
Date: Fri, 06 Feb 2026 09:30:00 +0000
Message-ID: <mixed-1@example.invalid>
MIME-Version: 1.0
Content-Type: multipart/mixed; boundary="m1"

--m1
Content-Type: multipart/alternative; boundary="a1"

--a1
Content-Type: text/plain; charset=utf-8

See the report.
--a1
Content-Type: text/html; charset=utf-8

<p>See the <b>report</b>.</p>
--a1--
--m1
Content-Type: application/pdf; name="report.pdf"
Content-Disposition: attachment; filename="report.pdf"
Content-Transfer-Encoding: base64

JVBERi0xLjQKJcOkw7zDtsOfCjEgMCBvYmoKPDw+PgplbmRvYmoKdHJhaWxlcgo8PD4+CiUlRU9G
Cg==
--m1
Content-Type: text/csv; name="a/b.csv"
Content-Disposition: attachment; filename="a/b.csv"

x,y
1,2
--m1--
`},
	{"no-subject-no-id", `From: nobody@example.invalid
To: bob@example.invalid
Date: Sat, 07 Feb 2026 07:07:07 +0000
Content-Type: text/plain

No subject and no Message-ID.
`},
	{"latin1", `From: =?ISO-8859-1?Q?Andr=E9?= <andre@example.invalid>
To: bob@example.invalid
Subject: =?ISO-8859-1?Q?R=E9sum=E9?=
Date: Sun, 08 Feb 2026 10:00:00 +0100
Message-ID: <latin1@example.invalid>
MIME-Version: 1.0
Content-Type: text/plain; charset=iso-8859-1
Content-Transfer-Encoding: quoted-printable

Voil=E0 mon r=E9sum=E9.
`},
	{"flowed", `From: flow@example.invalid
To: bob@example.invalid
Subject: Flowed text
Date: Mon, 09 Feb 2026 10:00:00 +0000
Message-ID: <flowed@example.invalid>
MIME-Version: 1.0
Content-Type: text/plain; charset=utf-8; format=flowed

This line is soft
wrapped by the sender.
> quoted
Plain end.
`},
	{"html-only", `From: html@example.invalid
To: bob@example.invalid
Subject: HTML only
Date: Tue, 10 Feb 2026 10:00:00 +0000
Message-ID: <html-only@example.invalid>
MIME-Version: 1.0
Content-Type: text/html; charset=utf-8

<html><body><h1>Title</h1><p>Para one &amp; two.</p><ul><li>a</li><li>b</li></ul></body></html>
`},
	{"rfc2231-filename", `From: alice@example.invalid
To: bob@example.invalid
Subject: Encoded filename
Date: Wed, 11 Feb 2026 10:00:00 +0000
Message-ID: <rfc2231@example.invalid>
MIME-Version: 1.0
Content-Type: multipart/mixed; boundary="r1"

--r1
Content-Type: text/plain; charset=utf-8

Body.
--r1
Content-Type: application/octet-stream
Content-Disposition: attachment; filename*=UTF-8''%E6%8A%A5%E5%91%8A.txt
Content-Transfer-Encoding: base64

aGVsbG8=
--r1--
`},
	{"inline-cid", `From: alice@example.invalid
To: bob@example.invalid
Subject: Inline image
Date: Thu, 12 Feb 2026 10:00:00 +0000
Message-ID: <cid@example.invalid>
MIME-Version: 1.0
Content-Type: multipart/related; boundary="c1"

--c1
Content-Type: text/html; charset=utf-8

<p>Logo: <img src="cid:logo1"></p>
--c1
Content-Type: image/png
Content-ID: <logo1>
Content-Disposition: inline; filename="logo.png"
Content-Transfer-Encoding: base64

iVBORw0KGgo=
--c1--
`},
	{"gb2312", `From: =?GB2312?B?wO7LxA==?= <li@example.invalid>
To: bob@example.invalid
Subject: =?GB2312?B?xOO6ww==?=
Date: Fri, 13 Feb 2026 10:00:00 +0800
Message-ID: <gb2312@example.invalid>
MIME-Version: 1.0
Content-Type: text/plain; charset=gb2312
Content-Transfer-Encoding: base64

xOO6w6Gj
`},
	{"bad-date-group", `From: alice@example.invalid
To: undisclosed-recipients:;
Subject: Weird date
Date: not a date at all
Message-ID: no-angle-brackets@example.invalid
Content-Type: text/plain; charset=utf-8

Body with a bad date.
`},
	{"text-plus-html-mixed", `From: alice@example.invalid
To: bob@example.invalid
Subject: Text then html in mixed
Date: Sat, 14 Feb 2026 10:00:00 +0000
Message-ID: <mixed-th@example.invalid>
MIME-Version: 1.0
Content-Type: multipart/mixed; boundary="x1"

--x1
Content-Type: text/plain; charset=utf-8

Visit https://example.invalid/page now.
--x1
Content-Type: text/html; charset=utf-8

<p>second</p>
--x1--
`},
}
