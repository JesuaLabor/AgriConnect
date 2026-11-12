package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

var (
	ErrSelfChat       = errors.New("cannot chat with yourself")
	ErrNotParticipant = errors.New("unauthorized: not a participant in this conversation")
	// ErrInvalidConversation is returned for a conversation id that is not an id.
	ErrInvalidConversation = errors.New("invalid conversation ID")
	// ErrMarketChat: governance accounts do not contact sellers about a listing or an order.
	// ErrBlockedChat: one of the two has blocked the other.
	ErrBlockedChat = errors.New("you cannot message this person")
	ErrMarketChat  = errors.New("Platform and municipality accounts cannot start a chat about a marketplace listing")
)

type ChatService struct {
	chatRepo  *repository.ChatRepository
	userRepo  *repository.UserRepository
	notifRepo *repository.NotificationRepository
	social    *repository.SocialRepository // optional; set with SetSocial
	counter   Counter                      // optional; set with SetLimits
	limits    ChatLimits
	onLimited func(kind string) // optional; see SetOnLimited
}

// SetSocial makes a block, in either direction, end messaging between the two people.
func (s *ChatService) SetSocial(r *repository.SocialRepository) { s.social = r }

func (s *ChatService) blocked(ctx context.Context, a, b bson.ObjectID) error {
	if s.social == nil {
		return nil
	}
	blocked, err := s.social.BlockedEitherWay(ctx, a, b)
	if err != nil {
		return err
	}
	if blocked {
		return ErrBlockedChat
	}
	return nil
}

func NewChatService(
	chatRepo *repository.ChatRepository,
	userRepo *repository.UserRepository,
	notifRepo *repository.NotificationRepository,
) *ChatService {
	return &ChatService{
		chatRepo:  chatRepo,
		userRepo:  userRepo,
		notifRepo: notifRepo,
	}
}

// FindOrCreateConversation retrieves an existing chat between two users or creates a new one.
func (s *ChatService) FindOrCreateConversation(
	ctx context.Context,
	currentUserIDStr string,
	recipientIDStr string,
	chatCtx *models.ChatContext,
	initialMessage string,
) (*models.Conversation, error) {
	if currentUserIDStr == recipientIDStr {
		return nil, ErrSelfChat
	}

	currentUID, err := bson.ObjectIDFromHex(currentUserIDStr)
	if err != nil {
		return nil, fmt.Errorf("invalid sender ID: %w", err)
	}

	recipientUID, err := bson.ObjectIDFromHex(recipientIDStr)
	if err != nil {
		return nil, fmt.Errorf("invalid recipient ID: %w", err)
	}

	// Fetch participant user records
	currentUser, err := s.userRepo.FindByID(ctx, currentUID)
	if err != nil {
		return nil, fmt.Errorf("lookup sender user: %w", err)
	}

	recipientUser, err := s.userRepo.FindByID(ctx, recipientUID)
	if err != nil {
		return nil, fmt.Errorf("lookup recipient user: %w", err)
	}

	if err := s.blocked(ctx, currentUID, recipientUID); err != nil {
		return nil, err
	}
	if isGovernanceRole(currentUser.Role) && chatCtx != nil && chatCtx.Type != "" && chatCtx.Type != models.ChatContextGeneral {
		return nil, ErrMarketChat
	}

	currentUserName := strings.TrimSpace(currentUser.FirstName + " " + currentUser.LastName)
	if currentUserName == "" {
		currentUserName = currentUser.Email
	}

	recipientUserName := strings.TrimSpace(recipientUser.FirstName + " " + recipientUser.LastName)
	if recipientUserName == "" {
		recipientUserName = recipientUser.Email
	}

	participants := []models.ConversationParticipant{
		{
			UserID:   currentUser.ID,
			Name:     currentUserName,
			Role:     currentUser.Role,
			PhotoURL: currentUser.PhotoURL,
		},
		{
			UserID:   recipientUser.ID,
			Name:     recipientUserName,
			Role:     recipientUser.Role,
			PhotoURL: recipientUser.PhotoURL,
		},
	}

	// A first message must be a good message, and starting many new conversations is limited: all of it is checked BEFORE anything is created,
	// so a refused request leaves no empty conversation behind. Opening a conversation that already exists is never limited.
	wantsMessage := strings.TrimSpace(initialMessage) != "" || (chatCtx != nil && chatCtx.Title != "")
	if strings.TrimSpace(initialMessage) != "" {
		if _, err := cleanContent(initialMessage, false); err != nil {
			return nil, err
		}
	}
	exists, err := s.chatRepo.ConversationExists(ctx, currentUID, recipientUID)
	if err != nil {
		return nil, err
	}
	if !exists {
		if err := s.allowNewConversation(ctx, currentUser); err != nil {
			return nil, err
		}
	}
	if wantsMessage {
		if err := s.allowSend(ctx, currentUID); err != nil {
			return nil, err
		}
	}

	conv, err := s.chatRepo.FindOrCreateConversation(ctx, currentUID, recipientUID, chatCtx, participants)
	if err != nil {
		return nil, err
	}

	// If an initial message or product card inquiry is requested, send it immediately
	if wantsMessage {
		content := strings.TrimSpace(initialMessage)
		var pCard *models.ProductCard

		if chatCtx != nil && chatCtx.Title != "" {
			pCard = &models.ProductCard{
				Type:  chatCtx.Type,
				ID:    chatCtx.ReferenceID,
				Title: chatCtx.Title,
				Image: chatCtx.Image,
				Price: chatCtx.Price,
				Unit:  chatCtx.Unit,
			}
			if content == "" {
				content = fmt.Sprintf("Hi! I'm inquiring about %s.", chatCtx.Title)
			}
		}

		_, _ = s.send(ctx, conv.ID.Hex(), currentUserIDStr, content, pCard, false) // already checked and counted above
		// Reload updated conversation with last_message
		conv, _ = s.chatRepo.GetConversationByID(ctx, conv.ID)
	}

	s.withPositions(ctx, []models.Conversation{*conv})
	return conv, nil
}

// ListConversations returns all conversations for a user (or municipal inbox for LGU Staff).
func (s *ChatService) ListConversations(ctx context.Context, userIDStr string) ([]models.Conversation, error) {
	convs, err := s.listConversations(ctx, userIDStr)
	if err != nil {
		return nil, err
	}
	s.withPositions(ctx, convs)
	return convs, nil
}

// withPositions fills each staff participant's current job title from their profile. It is best effort: the
// title is a display label, so a failed lookup only leaves it out.
func (s *ChatService) withPositions(ctx context.Context, convs []models.Conversation) {
	var ids []bson.ObjectID
	seen := map[bson.ObjectID]bool{}
	for i := range convs {
		for _, p := range convs[i].Participants {
			if models.IsStaffRole(p.Role) && !seen[p.UserID] {
				seen[p.UserID] = true
				ids = append(ids, p.UserID)
			}
		}
	}
	if len(ids) == 0 {
		return
	}
	users, err := s.userRepo.FindUsers(ctx, bson.M{"_id": bson.M{"$in": ids}})
	if err != nil {
		return
	}
	position := make(map[bson.ObjectID]string, len(users))
	for i := range users {
		position[users[i].ID] = users[i].Position
	}
	for i := range convs {
		for j := range convs[i].Participants {
			convs[i].Participants[j].Position = position[convs[i].Participants[j].UserID] // #nosec G602 -- j ranges over this very slice
		}
	}
}

func (s *ChatService) listConversations(ctx context.Context, userIDStr string) ([]models.Conversation, error) {
	uOID, err := bson.ObjectIDFromHex(userIDStr)
	if err != nil {
		return nil, fmt.Errorf("invalid user ID: %w", err)
	}

	currentUser, err := s.userRepo.FindByID(ctx, uOID)
	if err == nil && currentUser != nil {
		if models.IsStaffRole(currentUser.Role) && !currentUser.TenantID.IsZero() {
			ids, err := s.tenantTeamIDs(ctx, currentUser.TenantID)
			if err != nil {
				return nil, err
			}
			return s.chatRepo.ListLGUConversations(ctx, ids)
		}
		if currentUser.Role == models.RoleSuperAdmin {
			return s.chatRepo.ListSuperAdminConversations(ctx, uOID)
		}
	}

	return s.chatRepo.ListUserConversations(ctx, uOID)
}

// GetConversationByID returns a conversation if the user is a participant or role-authorized.
func (s *ChatService) GetConversationByID(ctx context.Context, convIDStr, userIDStr string) (*models.Conversation, error) {
	cOID, err := bson.ObjectIDFromHex(convIDStr)
	if err != nil {
		return nil, ErrInvalidConversation
	}
	uOID, err := bson.ObjectIDFromHex(userIDStr)
	if err != nil {
		return nil, fmt.Errorf("invalid user ID: %w", err)
	}

	conv, err := s.chatRepo.GetConversationByID(ctx, cOID)
	if err != nil {
		return nil, err
	}

	currentUser, _ := s.userRepo.FindByID(ctx, uOID)

	isParticipant := false
	for _, p := range conv.ParticipantIDs {
		if p == uOID {
			isParticipant = true
			break
		}
	}
	// Beyond their own conversations, only two inboxes are shared: the Platform Admin's support threads, and
	// a tenant team's inbox (conversations that include any member of the same tenant's team). Having the
	// same role as a participant proves nothing.
	if !isParticipant && currentUser != nil && currentUser.Status == models.StatusApproved {
		switch {
		case currentUser.Role == models.RoleSuperAdmin:
			for _, part := range conv.Participants {
				if part.Role == models.RoleSuperAdmin {
					isParticipant = true
					break
				}
			}
		case models.IsStaffRole(currentUser.Role) && !currentUser.TenantID.IsZero():
			team, err := s.tenantTeamIDs(ctx, currentUser.TenantID)
			if err != nil {
				return nil, err
			}
		inbox:
			for _, p := range conv.ParticipantIDs {
				for _, t := range team {
					if p == t {
						isParticipant = true
						break inbox
					}
				}
			}
		}
	}
	if !isParticipant {
		return nil, ErrNotParticipant
	}

	s.withPositions(ctx, []models.Conversation{*conv})
	return conv, nil
}

// tenantTeamIDs lists the accounts of a tenant's own team (its admins and LGU staff).
func (s *ChatService) tenantTeamIDs(ctx context.Context, tenantID bson.ObjectID) ([]bson.ObjectID, error) {
	team, err := s.userRepo.FindUsers(ctx, bson.M{"tenant_id": tenantID, "role": bson.M{"$in": []models.Role{models.RoleTenantAdmin, models.RoleLGUStaff}}})
	if err != nil {
		return nil, err
	}
	ids := make([]bson.ObjectID, 0, len(team))
	for i := range team {
		ids = append(ids, team[i].ID)
	}
	return ids, nil
}

// ListMessages fetches messages in a conversation.
func (s *ChatService) ListMessages(ctx context.Context, convIDStr, userIDStr string, page ...repository.Page) ([]models.ChatMessage, error) {
	cOID, err := bson.ObjectIDFromHex(convIDStr)
	if err != nil {
		return nil, ErrInvalidConversation
	}

	_, err = s.GetConversationByID(ctx, convIDStr, userIDStr)
	if err != nil {
		return nil, err
	}

	if len(page) > 0 && page[0].Limit > 0 {
		// a paged client gets the newest messages first, and older ones with `before` (the unpaged call keeps its old behaviour)
		return s.chatRepo.ListMessagesPage(ctx, cOID, page[0])
	}
	return s.chatRepo.ListMessages(ctx, cOID, 100)
}

// SendMessage delivers a new message to a conversation.
func (s *ChatService) SendMessage(
	ctx context.Context,
	convIDStr, senderIDStr, content string,
	productCard *models.ProductCard,
) (*models.ChatMessage, error) {
	return s.send(ctx, convIDStr, senderIDStr, content, productCard, true)
}

// send delivers one message. With check it first validates the text (not empty, not longer than MaxChatMessageChars) and counts it against
// the sender's per-minute limit; the first message of a new conversation is checked by the caller and comes in with check false.
func (s *ChatService) send(
	ctx context.Context,
	convIDStr, senderIDStr, content string,
	productCard *models.ProductCard,
	check bool,
) (*models.ChatMessage, error) {
	if check {
		cleaned, err := cleanContent(content, productCard != nil)
		if err != nil {
			return nil, err
		}
		content = cleaned
	}
	conv, err := s.GetConversationByID(ctx, convIDStr, senderIDStr)
	if err != nil {
		return nil, err
	}

	senderUID, _ := bson.ObjectIDFromHex(senderIDStr)
	var recipientUID bson.ObjectID
	for _, p := range conv.ParticipantIDs {
		if p != senderUID {
			recipientUID = p
			break
		}
	}
	if recipientUID.IsZero() {
		return nil, errors.New("recipient not found in conversation")
	}

	senderUser, err := s.userRepo.FindByID(ctx, senderUID)
	if err != nil {
		return nil, fmt.Errorf("find sender user: %w", err)
	}

	if err := s.blocked(ctx, senderUID, recipientUID); err != nil {
		return nil, err
	}
	if productCard != nil && isGovernanceRole(senderUser.Role) {
		return nil, ErrMarketChat
	}
	if check {
		if err := s.allowSend(ctx, senderUID); err != nil {
			return nil, err
		}
	}

	senderName := strings.TrimSpace(senderUser.FirstName + " " + senderUser.LastName)
	if senderName == "" {
		senderName = senderUser.Email
	}

	msg := &models.ChatMessage{
		ConversationID: conv.ID,
		SenderID:       senderUID,
		SenderName:     senderName,
		SenderRole:     senderUser.Role,
		SenderPhoto:    senderUser.PhotoURL,
		RecipientID:    recipientUID,
		Content:        content,
		ProductCard:    productCard,
	}

	if err := s.chatRepo.CreateMessage(ctx, msg); err != nil {
		return nil, err
	}

	// Trigger in-app notification to the recipient
	if s.notifRepo != nil {
		preview := content
		if len(preview) > 60 {
			preview = preview[:60] + "..."
		}
		_ = s.notifRepo.CreateNotification(ctx, &models.Notification{
			UserID:  recipientUID,
			Title:   fmt.Sprintf("💬 Message from %s", senderName),
			Message: preview,
			Type:    models.NotificationType("chat_message"),
			Link:    "/messages",
		})
	}

	return msg, nil
}

// MarkAsRead marks all messages in the conversation as read for the user.
func (s *ChatService) MarkAsRead(ctx context.Context, convIDStr, userIDStr string) error {
	cOID, err := bson.ObjectIDFromHex(convIDStr)
	if err != nil {
		return ErrInvalidConversation
	}
	uOID, err := bson.ObjectIDFromHex(userIDStr)
	if err != nil {
		return fmt.Errorf("invalid user ID: %w", err)
	}
	// the conversation must exist and be one the person may use: marking another's (or a missing) conversation read is a 404, not a quiet 200
	if _, err := s.GetConversationByID(ctx, convIDStr, userIDStr); err != nil {
		return err
	}

	return s.chatRepo.MarkConversationAsRead(ctx, cOID, uOID)
}

// GetTotalUnreadCount returns total unread messages across all chats.
func (s *ChatService) GetTotalUnreadCount(ctx context.Context, userIDStr string) (int, error) {
	uOID, err := bson.ObjectIDFromHex(userIDStr)
	if err != nil {
		return 0, fmt.Errorf("invalid user ID: %w", err)
	}
	return s.chatRepo.GetTotalUnreadCount(ctx, uOID)
}
