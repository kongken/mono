package application

import (
	"context"
	"io"

	"github.com/kongken/mono/internal/mail/core"
	"github.com/kongken/mono/internal/mail/limits"
	"github.com/kongken/mono/internal/mail/provider"
	mailv1 "github.com/kongken/mono/pkg/proto/mail/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// MessageService implements mail.v1.MessageService: reading, and nothing else.
type MessageService struct {
	mailv1.UnimplementedMessageServiceServer
	core  *core.Service
	limit Limiter
}

func NewMessageService(c *core.Service, l Limiter) *MessageService {
	return &MessageService{core: c, limit: l}
}

// reader returns the caller after counting the call.
func reader(ctx context.Context, l Limiter, b limits.Budget) (string, error) {
	user, err := caller(ctx)
	if err != nil {
		return "", err
	}
	if err = spend(ctx, l, b, user); err != nil {
		return "", toStatus(ctx, b.Name, err)
	}
	return user, nil
}

func (s *MessageService) ListLabels(ctx context.Context, req *mailv1.ListLabelsRequest) (*mailv1.ListLabelsResponse, error) {
	user, err := reader(ctx, s.limit, limits.Read)
	if err != nil {
		return nil, err
	}
	labels, err := s.core.Labels(ctx, user, req.GetMailboxId())
	if err != nil {
		return nil, toStatus(ctx, "ListLabels", err)
	}
	res := &mailv1.ListLabelsResponse{}
	for _, l := range labels {
		res.Labels = append(res.Labels, &mailv1.Label{Id: l.ID, Name: l.Name, System: l.System})
	}
	return res, nil
}

func (s *MessageService) ListThreads(ctx context.Context, req *mailv1.ListThreadsRequest) (*mailv1.ListThreadsResponse, error) {
	user, err := reader(ctx, s.limit, limits.Read)
	if err != nil {
		return nil, err
	}
	threads, next, err := s.core.Threads(ctx, user, req.GetMailboxId(), provider.ThreadQuery{LabelID: req.GetLabelId(), Query: req.GetQuery(),
		PageSize: int(req.GetPageSize()), PageToken: req.GetPageToken()})
	if err != nil {
		return nil, toStatus(ctx, "ListThreads", err)
	}
	res := &mailv1.ListThreadsResponse{NextPageToken: next}
	for _, t := range threads {
		res.Threads = append(res.Threads, &mailv1.ThreadSummary{Id: t.ID, Subject: t.Subject, Senders: t.Senders, Snippet: t.Snippet,
			Date: timestamppb.New(t.Date), Unread: t.Unread, MessageCount: int32(t.Messages)})
	}
	return res, nil
}

func addressOut(a provider.Address) *mailv1.Address {
	return &mailv1.Address{Name: a.Name, Email: a.Email}
}

func addressesOut(list []provider.Address) []*mailv1.Address {
	var out []*mailv1.Address
	for _, a := range list {
		out = append(out, addressOut(a))
	}
	return out
}

func (s *MessageService) GetThread(ctx context.Context, req *mailv1.GetThreadRequest) (*mailv1.GetThreadResponse, error) {
	user, err := reader(ctx, s.limit, limits.Read)
	if err != nil {
		return nil, err
	}
	t, err := s.core.Thread(ctx, user, req.GetMailboxId(), req.GetThreadId())
	if err != nil {
		return nil, toStatus(ctx, "GetThread", err)
	}
	res := &mailv1.GetThreadResponse{Id: t.ID, Subject: t.Subject}
	for _, m := range t.Messages {
		out := &mailv1.Message{Id: m.ID, From: addressOut(m.From), To: addressesOut(m.To), Cc: addressesOut(m.Cc), Date: timestamppb.New(m.Date), Subject: m.Subject,
			Unread: m.Unread, TextBody: m.Text, HtmlBody: m.HTML, BodyTruncated: m.Truncated}
		for _, a := range m.Attachments {
			out.Attachments = append(out.Attachments, &mailv1.Attachment{Id: a.ID, Filename: a.Filename, ContentType: a.ContentType, Size: a.Size})
		}
		res.Messages = append(res.Messages, out)
	}
	return res, nil
}

// ContentService implements mail.v1.ContentService.
type ContentService struct {
	mailv1.UnimplementedContentServiceServer
	core  *core.Service
	limit Limiter
}

func NewContentService(c *core.Service, l Limiter) *ContentService {
	return &ContentService{core: c, limit: l}
}

const chunkSize = 64 << 10

// pump sends body in chunks. An incomplete source ends the stream with an error.
func pump(ctx context.Context, method string, body io.ReadCloser, send func([]byte) error) error {
	defer body.Close()
	buf := make([]byte, chunkSize)
	for {
		n, err := io.ReadFull(body, buf)
		if n > 0 {
			if serr := send(buf[:n]); serr != nil {
				return serr
			}
		}
		switch err {
		case nil:
		case io.EOF, io.ErrUnexpectedEOF: // the end of a complete source; ReadFull reports a short last chunk this way
			return nil
		default:
			return toStatus(ctx, method, core.ProviderError(err))
		}
	}
}

func (s *ContentService) OpenAttachment(req *mailv1.OpenAttachmentRequest, stream mailv1.ContentService_OpenAttachmentServer) error {
	ctx := stream.Context()
	user, err := reader(ctx, s.limit, limits.Download)
	if err != nil {
		return err
	}
	name, body, err := s.core.OpenAttachment(ctx, user, req.GetMailboxId(), req.GetMessageId(), req.GetAttachmentId())
	if err != nil {
		return toStatus(ctx, "OpenAttachment", err)
	}
	if err = stream.Send(&mailv1.OpenAttachmentResponse{Part: &mailv1.OpenAttachmentResponse_Info{Info: &mailv1.AttachmentInfo{Filename: name}}}); err != nil {
		_ = body.Close()
		return err
	}
	return pump(ctx, "OpenAttachment", body, func(b []byte) error {
		return stream.Send(&mailv1.OpenAttachmentResponse{Part: &mailv1.OpenAttachmentResponse_Data{Data: b}})
	})
}

func (s *ContentService) OpenMessage(req *mailv1.OpenMessageRequest, stream mailv1.ContentService_OpenMessageServer) error {
	ctx := stream.Context()
	user, err := reader(ctx, s.limit, limits.Download)
	if err != nil {
		return err
	}
	body, err := s.core.OpenMessage(ctx, user, req.GetMailboxId(), req.GetMessageId())
	if err != nil {
		return toStatus(ctx, "OpenMessage", err)
	}
	return pump(ctx, "OpenMessage", body, func(b []byte) error { return stream.Send(&mailv1.OpenMessageResponse{Data: b}) })
}
