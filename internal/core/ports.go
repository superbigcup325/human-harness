package core

import "context"

// Workbench is the service boundary consumed by the web and messaging
// adapters. Identity and authorization must be enforced inside implementations.
type Workbench interface {
	Health(context.Context) error
	Role(context.Context, string, string) (string, error)
	Project(string) (Project, bool)
	ProjectForChat(string) (Project, bool)
	Visible(context.Context, string) []Project
	Begin(context.Context, string, string, Source, Fields, string) (Draft, error)
	Draft(context.Context, string, string) (Draft, error)
	Edit(context.Context, string, string, Fields) (Draft, error)
	Confirm(context.Context, string, string, int64, int64) (int64, error)
	Suggest(context.Context, Draft) ([]Ticket, error)
	Linked(context.Context, string, string, string) (Draft, error)
	FeishuReply(context.Context, string, string, string) (Draft, bool, error)
	ApplyFeishuMessage(context.Context, string, string, Source, string, Draft, Fields) error
	MarkFeishuReplySent(context.Context, Draft, string) error
	List(context.Context, string, string) ([]Ticket, error)
	Get(context.Context, string, int64) (Ticket, []Record, error)
	Update(context.Context, string, int64, string, string, *string) error
	ChooseDiscussionAction(context.Context, string, string, string, string, string, int) (Draft, bool, error)
	MarkDiscussionDraftSent(context.Context, string, string, Draft) error
	DiscussionByMessage(context.Context, string, string, DiscussionSource) (Discussion, error)
	DiscussionInChat(context.Context, string, string, string, string, string) (Discussion, error)
	SaveDiscussion(context.Context, string, string, DiscussionSource, DiscussionNotes) (Discussion, error)
	MarkDiscussionSent(context.Context, string, Discussion) error
	AuditIntake(context.Context, string, string, string) error
}

func (s *Service) Health(ctx context.Context) error  { return s.DB.PingContext(ctx) }
func (s *Service) Project(id string) (Project, bool) { p, ok := s.Projects[id]; return p, ok }
func (s *Service) ProjectForChat(chat string) (Project, bool) {
	if chat == "" {
		return Project{}, false
	}
	for _, p := range s.Projects {
		if p.ChatID == chat {
			return p, true
		}
	}
	return Project{}, false
}

var _ Workbench = (*Service)(nil)
