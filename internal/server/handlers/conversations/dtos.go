package conversations

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"school-money-posix/backend/internal/database/conversation"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/handlers/avatar"
	"school-money-posix/backend/internal/storage"
)

const maxMessageLength = 2000

type UserResponse struct {
	ID        int64   `json:"id"`
	FirstName string  `json:"firstName"`
	LastName  string  `json:"lastName"`
	AvatarURL *string `json:"avatarUrl"`
}

func newUserResponse(user *model.User, store storage.Storage) UserResponse {
	return UserResponse{
		ID:        user.ID,
		FirstName: user.FirstName,
		LastName:  user.LastName,
		AvatarURL: avatar.URL(store, user.AvatarID),
	}
}

type SendMessageRequest struct {
	Body string `json:"body" binding:"required" example:"Hello, when is the trip?"`
}

func (request SendMessageRequest) trimmedBody() (string, error) {
	body := strings.TrimSpace(request.Body)
	if body == "" {
		return "", errors.New("body must not be blank")
	}
	if utf8.RuneCountInString(body) > maxMessageLength {
		return "", errors.New("body must not be longer than 2000 characters")
	}
	return body, nil
}

type MessageResponse struct {
	ID        int64        `json:"id"`
	Body      string       `json:"body"`
	CreatedAt time.Time    `json:"createdAt"`
	Sender    UserResponse `json:"sender"`
	Mine      bool         `json:"mine"`
}

func newMessageResponse(
	message *model.Message, userID int64, store storage.Storage,
) MessageResponse {
	return MessageResponse{
		ID:        message.ID,
		Body:      message.Body,
		CreatedAt: message.CreatedAt,
		Sender:    newUserResponse(&message.Sender, store),
		Mine:      message.SenderID == userID,
	}
}

type MessagesResponse struct {
	// Oldest first.
	Messages []MessageResponse `json:"messages"`
}

type ClassConversationResponse struct {
	ClassID     int64        `json:"classId"`
	ClassName   string       `json:"className" example:"3B"`
	School      string       `json:"school" example:"Maple Primary School"`
	Treasurer   UserResponse `json:"treasurer"`
	ParentCount int64        `json:"parentCount"`
	UnreadCount int64        `json:"unreadCount"`
}

type UserWithRoleResponse struct {
	UserResponse
	Role      conversation.RoleName `json:"role,omitempty" enums:"admin,treasurer,parent"`
	ClassName string                `json:"className,omitempty" example:"3B"`
	School    string                `json:"school,omitempty"`
	ChildName string                `json:"childName,omitempty" example:"Lily"`
}

func newUserWithRoleResponse(
	user *model.User, role conversation.Role, store storage.Storage,
) UserWithRoleResponse {
	return UserWithRoleResponse{
		UserResponse: newUserResponse(user, store),
		Role:         role.Name,
		ClassName:    role.ClassName,
		School:       role.School,
		ChildName:    role.ChildName,
	}
}

type LastMessageResponse struct {
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
	Mine      bool      `json:"mine"`
}

type DirectConversationResponse struct {
	ID               int64                `json:"id"`
	OtherParticipant UserWithRoleResponse `json:"otherParticipant"`
	LastMessage      *LastMessageResponse `json:"lastMessage"`
	UnreadCount      int64                `json:"unreadCount"`
}

type DirectConversationsResponse struct {
	// Newest activity first, conversations without messages last.
	Conversations []DirectConversationResponse `json:"conversations"`
}

type StartDirectConversationRequest struct {
	UserID int64 `json:"userId" binding:"required,min=1" example:"12"`
}

type ContactsResponse struct {
	Contacts []UserWithRoleResponse `json:"contacts"`
}

type UnreadCountResponse struct {
	UnreadCount int64 `json:"unreadCount"`
}
