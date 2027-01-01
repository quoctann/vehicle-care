package user

import (
	"bytes"
	_ "embed"
	"html/template"
)

// tokenMail holds the copy shared by the plain-text and HTML alternatives.
type tokenMail struct {
	Subject string
	Title   string
	Intro   string
	Action  string
	Expiry  string
	Ignore  string
}

var verificationMail = tokenMail{
	Subject: "Xác thực email tài khoản Xế iu",
	Title:   "Xác thực email của bạn",
	Intro:   "Cảm ơn bạn đã đăng ký Xế iu. Hãy xác thực địa chỉ email này để hoàn tất.",
	Action:  "Xác thực email",
	Expiry:  "Liên kết có hiệu lực trong 24 giờ và chỉ dùng được một lần.",
	Ignore:  "Nếu bạn không đăng ký tài khoản, hãy bỏ qua email này.",
}

var resetMail = tokenMail{
	Subject: "Đặt lại mật khẩu Xế iu",
	Title:   "Đặt lại mật khẩu",
	Intro:   "Chúng tôi nhận được yêu cầu đặt lại mật khẩu cho tài khoản Xế iu của bạn.",
	Action:  "Đặt lại mật khẩu",
	Expiry:  "Liên kết có hiệu lực trong 30 phút và chỉ dùng được một lần.",
	Ignore:  "Nếu bạn không yêu cầu, hãy bỏ qua email này. Mật khẩu của bạn sẽ không thay đổi.",
}

// The layout uses nested tables, inline styles and bgcolor attributes because
// mail clients drop <style> blocks, flexbox and external CSS. It must stay
// readable with images blocked: the logo is decorative, beside a text name.
//
//go:embed templates/account_mail.html
var tokenHTMLSource string

var tokenHTMLTemplate = template.Must(template.New("account-mail").Funcs(template.FuncMap{
	// Outlook for Windows ignores max-width, so give it a fixed-width wrapper.
	// html/template strips literal comments; these constants are trusted markup.
	"msoOpen": func() template.HTML {
		return `<!--[if mso]><table role="presentation" width="520" cellpadding="0" cellspacing="0" border="0"><tr><td><![endif]-->`
	},
	"msoClose": func() template.HTML { return `<!--[if mso]></td></tr></table><![endif]-->` },
}).Parse(tokenHTMLSource))

func (m tokenMail) text(email, link string) string {
	return m.Title + "\n\n" + m.Intro + "\nTài khoản: " + email + "\n\n" + m.Action + ":\n" + link + "\n\n" +
		m.Expiry + "\n" + m.Ignore + "\n\nEmail tự động từ Xế iu, vui lòng không trả lời.\n"
}

func (m tokenMail) html(email, siteURL, link string) (string, error) {
	var output bytes.Buffer
	err := tokenHTMLTemplate.Execute(&output, struct {
		tokenMail
		Email, SiteURL, LogoURL, Link string
	}{m, email, siteURL, siteURL + "/icons/apple-touch-icon.png", link})
	return output.String(), err
}
