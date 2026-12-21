package chat

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"school-money-posix/backend/internal/database/chat"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/handlers/avatar"
	"school-money-posix/backend/internal/storage"
)

const (
	maxBodyLength  = 2000
	defaultLimit   = 50
	maxLimit       = 100
)

type PersonResponse struct {
	ID        int64   `json:"id"`
	FirstName string  `json:"firstName"`
	LastName  string  `json:"lastName"`
	AvatarURL *string `json:"avatarUrl"`
}

func newPersonResponse(u *model.User, store storage.Storage) PersonResponse {
	return PersonResponse{ID: u.ID, FirstName: u.FirstName, LastName: u.LastName, AvatarURL: avatar.URL(store, u.AvatarID)}
}

type SendMessageRequest struct {
	Body string `json:"body" binding:"required" example:"Hello, when is the trip?"`
}

func (r SendMessageRequest) text() (string, error) {
	body := strings.TrimSpace(r.Body)
	if body == "" {
		return "", errors.New("body must not be blank")
	}
	if utf8.RuneCountInString(body) > maxBodyLength {
		return "", errors.New("body must not be longer than 2000 characters")
	}
	return body, nil
}

type MessageResponse struct {
	ID        int64          `json:"id"`
	Body      string         `json:"body"`
	CreatedAt time.Time      `json:"createdAt"`
	Sender    PersonResponse `json:"sender"`
	Mine      bool           `json:"mine"`
}

func newMessageResponse(m *model.Message, userID int64, store storage.Storage) MessageResponse {
	return MessageResponse{ID: m.ID, Body: m.Body, CreatedAt: m.CreatedAt, Sender: newPersonResponse(&m.Sender, store), Mine: m.SenderID == userID}
}

type MessagesResponse struct {
	// Oldest first.
	Messages []MessageResponse `json:"messages"`
}

type ClassChatResponse struct {
	ClassID     int64          `json:"classId"`
	Name        string         `json:"name" example:"3B"`
	School      string         `json:"school" example:"Szkoła Podstawowa nr 12 w Łodzi"`
	Treasurer   PersonResponse `json:"treasurer"`
	ParentCount int64          `json:"parentCount"`
	Unread      int64          `json:"unread"`
}

// ParticipantResponse is a person with who they are to the user: an admin, a class treasurer or a parent in a class.
type ParticipantResponse struct {
	PersonResponse
	Role      chat.Role `json:"role,omitempty" enums:"admin,treasurer,parent"`
	ClassName string    `json:"className,omitempty" example:"3B"`
	School    string    `json:"school,omitempty"`
	ChildName string    `json:"childName,omitempty" example:"Ola"`
}

func newParticipantResponse(u *model.User, c chat.Context, store storage.Storage) ParticipantResponse {
	return ParticipantResponse{PersonResponse: newPersonResponse(u, store), Role: c.Role, ClassName: c.ClassName, School: c.School, ChildName: c.ChildName}
}

type LastMessageResponse struct {
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
	Mine      bool      `json:"mine"`
}

type ConversationResponse struct {
	ID          int64                `json:"id"`
	Participant ParticipantResponse  `json:"participant"`
	LastMessage *LastMessageResponse `json:"lastMessage"`
	Unread      int64                `json:"unread"`
}

type ConversationsResponse struct {
	// Newest activity first, conversations without messages last.
	Conversations []ConversationResponse `json:"conversations"`
}

type StartConversationRequest struct {
	UserID int64 `json:"userId" binding:"required,min=1" example:"12"`
}

type CandidatesResponse struct {
	Candidates []ParticipantResponse `json:"candidates"`
}

type UnreadResponse struct {
	Unread int64 `json:"unread"`
}
