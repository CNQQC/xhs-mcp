package main

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/go-rod/rod"
	"github.com/sirupsen/logrus"
	"github.com/xpzouying/xiaohongshu-mcp/cookies"
	"github.com/xpzouying/xiaohongshu-mcp/internal/browserpool"
	"github.com/xpzouying/xiaohongshu-mcp/xiaohongshu"
)

// LoginStatusResponse 登录状态响应
type LoginStatusResponse struct {
	IsLoggedIn bool   `json:"is_logged_in"`
	Username   string `json:"username,omitempty"` // 当前登录账号的昵称
	UserID     string `json:"user_id,omitempty"`  // 用户唯一标识（个人主页 URL 中的 ID）
}

// LoginQrcodeResponse 登录扫码二维码
type LoginQrcodeResponse struct {
	Timeout    string `json:"timeout"`
	IsLoggedIn bool   `json:"is_logged_in"`
	Img        string `json:"img,omitempty"`
}

// VerificationQrcodeResponse 安全验证扫码二维码。未被拦截时返回说明及页面地址。
type VerificationQrcodeResponse struct {
	Blocked    bool   `json:"blocked"`
	Message    string `json:"message"`
	Timeout    string `json:"timeout,omitempty"`
	Img        string `json:"img,omitempty"`
	PageURL    string `json:"page_url,omitempty"`
	VerifyType string `json:"verify_type,omitempty"`
	VerifyBiz  string `json:"verify_biz,omitempty"`

	// VerifyURL 浏览器直达的一次性验证网页。没配 XHS_PUBLIC_BASE_URL 时为空——
	// 服务端猜不到自己的公网地址，宁可不给，也不能给一条点不开的。
	VerifyURL string `json:"verify_url,omitempty"`
	// VerifyPath 签发成功时返回的相对路径，供用户自己拼接。
	VerifyPath string `json:"verify_path,omitempty"`
}

// DeleteCookies 删除 cookies 文件，用于登录重置
func (s *XiaohongshuService) DeleteCookies(ctx context.Context) error {
	cookiePath := cookies.GetCookiesFilePath()
	cookieLoader := cookies.NewLoadCookie(cookiePath)
	if err := cookieLoader.DeleteCookies(); err != nil {
		return err
	}
	s.feedBatches.invalidate()
	return nil
}

// CheckLoginStatus 检查登录状态
func (s *XiaohongshuService) CheckLoginStatus(ctx context.Context) (*LoginStatusResponse, error) {
	return browserpool.WithPage(ctx, s.browsers, func(page *rod.Page) (*LoginStatusResponse, error) {
		loginAction := xiaohongshu.NewLogin(page)

		isLoggedIn, err := loginAction.CheckLoginStatus(ctx)
		if err != nil {
			return nil, err
		}

		response := &LoginStatusResponse{
			IsLoggedIn: isLoggedIn,
		}

		// 已登录时从当前页读取真实账号信息；读不到只记 warn，不影响状态返回。
		if isLoggedIn {
			if user, err := loginAction.CurrentUser(ctx); err != nil {
				logrus.Warnf("failed to get current user info: %v", err)
			} else {
				response.Username = user.Nickname
				response.UserID = user.UserID
			}
		}

		return response, nil
	})
}

// 先等旧扫码会话还回名额。单名额部署中，顺序颠倒会让新请求等自己取消旧会话。
func (s *XiaohongshuService) openScan(ctx context.Context) (*rod.Page, func(), error) {
	if err := s.scans.cancelPending(ctx); err != nil {
		return nil, nil, err
	}
	return s.browsers.OpenPage(ctx, 0)
}

// GetLoginQrcode 获取登录的扫码二维码
func (s *XiaohongshuService) GetLoginQrcode(ctx context.Context) (*LoginQrcodeResponse, error) {
	page, cleanup, err := s.openScan(ctx)
	if err != nil {
		return nil, err
	}
	defer func() {
		if cleanup != nil {
			cleanup()
		}
	}()

	loginAction := xiaohongshu.NewLogin(page)
	img, loggedIn, err := loginAction.FetchQrcodeImage(ctx)
	if err != nil {
		return nil, err
	}

	var timeout time.Duration
	if !loggedIn {
		timeout = 4 * time.Minute
		s.waitScanInBackground(loginAction, page, cleanup, timeout)
		cleanup = nil // 后台会话接管
	}
	return &LoginQrcodeResponse{Timeout: timeout.String(), Img: img, IsLoggedIn: loggedIn}, nil
}

// waitScanInBackground 在后台等用户扫码，扫上了就存 cookie。
//
// 浏览器必须一直活着才检测得到扫码，所以这里不能提前关；但也不能任由它堆积——
// 再取一次二维码就会把上一个还在等的会话关掉，同一时刻只留一个。
func (s *XiaohongshuService) waitScanInBackground(
	loginAction *xiaohongshu.LoginAction, page *rod.Page, closeBrowser func(), timeout time.Duration,
) {
	ctxTimeout, cancel := context.WithTimeout(context.Background(), timeout)

	// released 等到浏览器真的关掉、名额票真的还回去才关闭，供 cancelPending 等待。
	released := make(chan struct{})

	seq := s.scans.start(cancel, released)
	logrus.Infof("等待扫码登录，会话 #%d，超时 %s", seq, timeout)

	go func() {
		// 这是一条裸 goroutine，没有 gin.Recovery 也没有 withPanicRecovery 兜着，
		// 漏一个 panic 出去就是整个进程退出——连带另外那张名额票和所有在途请求。
		// 注册在最前面，于是执行时排在最后：closeBrowser 自己 panic（Chromium 先崩了
		// 的话 rod 的 MustClose 就是 panic）也接得住。
		defer func() {
			if r := recover(); r != nil {
				logrus.Errorf("等待扫码登录的后台会话 #%d 出错: %v", seq, r)
			}
		}()
		defer close(released)
		defer closeBrowser()
		defer cancel()
		defer s.scans.finish(seq)

		if loginAction.WaitForLogin(ctxTimeout) {
			if err := saveCookies(page); err != nil {
				logrus.Errorf("扫码成功但保存 cookies 失败，会话 #%d: %v", seq, err)
				return
			}
			s.feedBatches.invalidate()
			logrus.Infof("扫码登录成功，cookies 已保存，会话 #%d", seq)
			return
		}

		// 没等到扫码：要么超时，要么被新取的二维码取代
		logrus.Infof("登录会话 #%d 结束，未检测到扫码（超时或已被新的二维码取代）", seq)
	}()
}

// GetVerificationQrcode 只导航一次。手机首次打开链接时直接复用这个会话。
func (s *XiaohongshuService) GetVerificationQrcode(ctx context.Context) (*VerificationQrcodeResponse, error) {
	sess, qrcode, err := s.startVerifySession(ctx, nil)
	if err != nil {
		return nil, err
	}
	if sess == nil {
		return &VerificationQrcodeResponse{
			Message: notBlockedMessage(qrcode.PageURL),
			PageURL: qrcode.PageURL,
		}, nil
	}
	link := sess.link
	link.attach(sess, qrcode.Img)
	verifyURL, verifyPath := "", ""
	if link.token != "" {
		verifyURL, verifyPath = verifyLinkAddress(link.token)
	}

	message := "检测到小红书安全验证"
	if qrcode.VerifyType != "" || qrcode.VerifyBiz != "" {
		message += fmt.Sprintf("（verifyType=%s verifyBiz=%s）", qrcode.VerifyType, qrcode.VerifyBiz)
	}

	return &VerificationQrcodeResponse{
		Blocked: true,
		Message: message,
		// 报的是「没人打开验证网页」时的上限。打开了那条链接就改由页面心跳续命，
		// 上限跟着变长（见 verify_link.go 的 verifyBeatTimeout / verifySessionMaxLife），
		// 而这句话是说给「只看对话里这张内联图」的人听的。
		Timeout:    verifyFirstBeatGrace.String(),
		Img:        qrcode.Img,
		PageURL:    qrcode.PageURL,
		VerifyType: qrcode.VerifyType,
		VerifyBiz:  qrcode.VerifyBiz,
		VerifyURL:  verifyURL,
		VerifyPath: verifyPath,
	}, nil
}

// notBlockedMessage 「这次没被拦」的说法。MCP/REST 和验证网页共用一套措辞。
//
// 话不能说成「无需验证」：这个分支同时盖着登录墙和任何没被识别出来的拦截形态，
// 一句「无需验证」会让调用方认定风控没问题，然后原地重试到死。
func notBlockedMessage(pageURL string) string {
	message := "当前这次访问未被安全验证拦截"
	if pageURL != "" {
		message += fmt.Sprintf("（页面停在 %s）", pageURL)
	}

	return message + "；若原操作仍然失败，请先用 check_login_status 确认登录态，或直接重试原操作"
}

// link 为空时按需签发新链接。网页恢复会话时沿用原链接。
// 未检测到拦截就立即释放浏览器，已取到二维码才移交给后台会话。
func (s *XiaohongshuService) startVerifySession(
	ctx context.Context, link *verifyLink,
) (*verifySession, *xiaohongshu.VerificationQrcode, error) {
	page, cleanup, err := s.openScan(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		if cleanup != nil {
			cleanup()
		}
	}()

	action := xiaohongshu.NewVerificationAction(page)
	qrcode, err := action.FetchQrcode(ctx)
	if err != nil {
		return nil, nil, err
	}
	if !qrcode.Blocked {
		return nil, qrcode, nil
	}

	if link == nil {
		link, err = s.links.issue()
		if err != nil {
			// 仍保留内联二维码的等待和 cookie 保存，首拍宽限结束后自动清理。
			logrus.Errorf("生成验证链接失败，仅返回内联二维码: %v", err)
			link = newVerifyLink()
		}
	}
	sess := newVerifySession(s, link, &verificationProbe{action: action, page: page}, cleanup)
	cleanup = nil
	return sess, qrcode, nil
}

// verificationProbe verifyProbe 的生产实现，把会话循环要用的三件事包在一起。
type verificationProbe struct {
	action *xiaohongshu.VerificationAction
	page   *rod.Page
}

func (p *verificationProbe) Live(ctx context.Context) (*xiaohongshu.LiveQrcode, error) {
	return p.action.Live(ctx)
}

func (p *verificationProbe) Verified() bool { return p.action.Verified() }

func (p *verificationProbe) SaveCookies() error { return saveCookies(p.page) }

// 读 cookie 时限制浏览器级 CDP 请求，避免后台会话占住名额。
const cookieReadTimeout = 10 * time.Second

func saveCookies(page *rod.Page) error {
	cks, err := page.Browser().Timeout(cookieReadTimeout).GetCookies()
	if err != nil {
		return err
	}

	data, err := json.Marshal(cks)
	if err != nil {
		return err
	}

	cookieLoader := cookies.NewLoadCookie(cookies.GetCookiesFilePath())
	return cookieLoader.SaveCookies(data)
}
