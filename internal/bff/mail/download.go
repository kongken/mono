package mail

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode"

	"connectrpc.com/connect"
	"github.com/gin-gonic/gin"
	"github.com/kongken/mono/internal/bff/session"
	"github.com/kongken/mono/internal/platform/httpx"
	"github.com/kongken/mono/internal/platform/rpcauth"
	mailv1 "github.com/kongken/mono/pkg/proto/mail/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/status"
)

// downloadTimeout bounds one download, slow readers included.
const downloadTimeout = 5 * time.Minute

// Downloads streams attachments and .eml files from the mail service to the browser. They come as
// a stream of small messages, so the size limit of internal gRPC messages does not apply to them
// and nothing is held in memory as a whole.
type Downloads struct {
	client         mailv1.ContentServiceClient
	authenticate   func(context.Context, http.Header) (session.BrowserSession, error)
	origins        []string
	clientIPHeader string
}

func NewDownloads(conn grpc.ClientConnInterface, authenticate func(context.Context, http.Header) (session.BrowserSession, error), origins []string, clientIPHeader string) *Downloads {
	return &Downloads{client: mailv1.NewContentServiceClient(conn), authenticate: authenticate, origins: origins, clientIPHeader: clientIPHeader}
}

const downloadBase = "/api/mail/mailboxes/:mailbox/messages/:message"

// Mount registers the routes; cors answers preflights and grants the registered origins.
func (d *Downloads) Mount(r gin.IRoutes, cors gin.HandlerFunc) {
	redact := func(c *gin.Context) { httpx.RedactSpan(c.Request, "/api/mail/mailboxes/[redacted]") }
	for path, handler := range map[string]gin.HandlerFunc{
		downloadBase + "/raw":                     d.message,
		downloadBase + "/attachments/:attachment": d.attachment,
	} {
		r.GET(path, redact, cors, handler)
		// A preflight from an origin that is not registered gets no grant and no hint.
		r.OPTIONS(path, redact, cors, func(c *gin.Context) { c.AbortWithStatus(http.StatusForbidden) })
	}
}

// caller authenticates the browser and describes it to the mail service. It has answered when ok
// is false.
func (d *Downloads) caller(c *gin.Context) (ctx context.Context, cancel context.CancelFunc, ok bool) {
	h := c.Request.Header
	c.Header("Cache-Control", "no-store")
	// Somebody else's page can make the browser ask, but gets nothing.
	if !session.ReadAllowed(h, d.origins, c.Request.Host) {
		c.AbortWithStatus(http.StatusForbidden)
		return nil, nil, false
	}
	ctx, cancel = context.WithTimeout(c.Request.Context(), downloadTimeout)
	browser, err := d.authenticate(ctx, h)
	expected := h.Get("X-Kongken-User")
	if err != nil || browser.UserID == "" || (expected != "" && expected != browser.UserID) {
		cancel()
		if err != nil && connect.CodeOf(err) != connect.CodeUnauthenticated {
			refuse(c, err)
		} else {
			c.AbortWithStatus(http.StatusUnauthorized)
		}
		return nil, nil, false
	}
	return rpcauth.WithCall(ctx, rpcauth.Call{
		UserID: browser.UserID, Channel: rpcauth.ChannelWeb, RequestID: rpcauth.NormalizeRequestID(h.Get("X-Request-Id")),
		ClientIP: httpx.ClientAddr(d.clientIPHeader, h, c.Request.RemoteAddr),
	}), cancel, true
}

var httpStatus = map[connect.Code]int{
	connect.CodeNotFound: http.StatusNotFound, connect.CodeInvalidArgument: http.StatusBadRequest, connect.CodeFailedPrecondition: http.StatusConflict,
	connect.CodeResourceExhausted: http.StatusTooManyRequests, connect.CodeUnavailable: http.StatusServiceUnavailable, connect.CodeDeadlineExceeded: http.StatusGatewayTimeout,
}

// refuse answers a failure from before the first byte with a status and the reason.
func refuse(c *gin.Context, err error) {
	var ce *connect.Error
	if _, isStatus := status.FromError(err); isStatus && !errors.As(err, &ce) {
		err = mapError(err)
	}
	code := http.StatusInternalServerError
	if s, ok := httpStatus[connect.CodeOf(err)]; ok {
		code = s
	}
	c.Header("Content-Type", "application/json")
	c.Status(code)
	_ = json.NewEncoder(c.Writer).Encode(map[string]string{"reason": reasonOf(err)})
}

// downloadName keeps a file name a file name: no paths, no control or direction characters.
func downloadName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ':' {
			return '_'
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == unicode.ReplacementChar {
			return -1
		}
		return r
	}, name)
	name = strings.TrimLeft(strings.TrimSpace(name), ".")
	if runes := []rune(name); len(runes) > 150 {
		name = string(runes[len(runes)-150:])
	}
	if name == "" {
		return "attachment"
	}
	return name
}

// serve sends the stream as a file to save. The content is somebody else's: it is never given a type
// a browser would render, and could do nothing if one did.
func serve(c *gin.Context, name string, first []byte, next func() ([]byte, error)) {
	h := c.Writer.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": downloadName(name)}))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	h.Set("Cross-Origin-Resource-Policy", "same-site")
	h.Set("Referrer-Policy", "no-referrer")
	c.Status(http.StatusOK)
	chunk := first
	for {
		if len(chunk) > 0 {
			if _, err := c.Writer.Write(chunk); err != nil {
				return
			}
		}
		var err error
		if chunk, err = next(); errors.Is(err, io.EOF) {
			return
		} else if err != nil {
			abort(c)
			return
		}
	}
}

// abort breaks the connection, so the browser sees a failed download and not a short file.
func abort(c *gin.Context) {
	if conn, _, err := http.NewResponseController(c.Writer).Hijack(); err == nil {
		_ = conn.Close()
		return
	}
	panic(http.ErrAbortHandler)
}

func (d *Downloads) message(c *gin.Context) {
	ctx, cancel, ok := d.caller(c)
	if !ok {
		return
	}
	defer cancel()
	stream, err := d.client.OpenMessage(ctx, &mailv1.OpenMessageRequest{MailboxId: c.Param("mailbox"), MessageId: c.Param("message")})
	if err != nil {
		refuse(c, err)
		return
	}
	next := func() ([]byte, error) {
		res, err := stream.Recv()
		return res.GetData(), err
	}
	first, err := next()
	if err != nil && !errors.Is(err, io.EOF) {
		refuse(c, err)
		return
	}
	serve(c, "message-"+c.Param("message")+".eml", first, next)
}

func (d *Downloads) attachment(c *gin.Context) {
	ctx, cancel, ok := d.caller(c)
	if !ok {
		return
	}
	defer cancel()
	stream, err := d.client.OpenAttachment(ctx, &mailv1.OpenAttachmentRequest{MailboxId: c.Param("mailbox"), MessageId: c.Param("message"), AttachmentId: c.Param("attachment")})
	if err != nil {
		refuse(c, err)
		return
	}
	head, err := stream.Recv()
	if err != nil {
		refuse(c, err)
		return
	}
	serve(c, head.GetInfo().GetFilename(), nil, func() ([]byte, error) {
		res, err := stream.Recv()
		return res.GetData(), err
	})
}
