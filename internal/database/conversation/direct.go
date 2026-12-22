package conversation

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"

	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

const maxContacts = 50

const (
	adminRolesQuery = `
		SELECT users.id AS user_id, 'admin' AS role_name, 0 AS rank,
			NULL::bigint AS class_id, '' AS class_name, '' AS school, '' AS child_name
		FROM users WHERE users.role = 'admin'`
	treasurerRolesQuery = `
		SELECT classes.treasurer_id AS user_id, 'treasurer' AS role_name, 1 AS rank,
			classes.id AS class_id, classes.name AS class_name, classes.school, '' AS child_name
		FROM classes WHERE true %s`
	parentRolesQuery = `
		SELECT child_parents.user_id, 'parent', 2,
			classes.id, classes.name, classes.school, children.first_name
		FROM class_memberships
		JOIN classes ON classes.id = class_memberships.class_id
		JOIN children ON children.id = class_memberships.child_id
		JOIN child_parents ON child_parents.child_id = children.id
		WHERE class_memberships.joined_at IS NOT NULL %s`

	userClassesFilter = `
		AND classes.id IN (
			SELECT id FROM classes WHERE treasurer_id = @me
			UNION
			SELECT own_memberships.class_id FROM class_memberships own_memberships
			JOIN child_parents own_child_parents
				ON own_child_parents.child_id = own_memberships.child_id
			WHERE own_memberships.joined_at IS NOT NULL AND own_child_parents.user_id = @me
		)`
)

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

type contactRow struct {
	model.User `gorm:"embedded"`
	RoleName   RoleName
	ClassID    *int64
	ClassName  string
	School     string
	ChildName  string
}

func (row contactRow) role() Role {
	return Role{
		Name:      row.RoleName,
		ClassID:   row.ClassID,
		ClassName: row.ClassName,
		School:    row.School,
		ChildName: row.ChildName,
	}
}

type roleRow struct {
	UserID    int64
	RoleName  RoleName
	ClassID   *int64
	ClassName string
	School    string
	ChildName string
}

func (row roleRow) role() Role {
	return Role{
		Name:      row.RoleName,
		ClassID:   row.ClassID,
		ClassName: row.ClassName,
		School:    row.School,
		ChildName: row.ChildName,
	}
}

func (repository *conversationRepository) ListContacts(
	ctx context.Context, userID int64, search string,
) ([]Contact, error) {
	return repository.listContacts(ctx, userID, search, 0, maxContacts)
}

func (repository *conversationRepository) IsContact(
	ctx context.Context, userID, otherUserID int64,
) (bool, error) {
	if userID == otherUserID {
		return false, nil
	}
	contacts, err := repository.listContacts(ctx, userID, "", otherUserID, 1)
	return len(contacts) > 0, err
}

func (repository *conversationRepository) listContacts(
	ctx context.Context, userID int64, search string, onlyUserID int64, limit int,
) ([]Contact, error) {
	adminCount, err := gorm.G[model.User](repository.db).
		Where("id = ? AND role = ?", userID, model.RoleAdmin).
		Count(ctx, "*")
	if err != nil {
		return nil, err
	}
	rolesQuery := adminRolesQuery +
		" UNION ALL " + withClassFilter(treasurerRolesQuery, userClassesFilter) +
		" UNION ALL " + withClassFilter(parentRolesQuery, userClassesFilter)
	if adminCount > 0 {
		rolesQuery = withClassFilter(treasurerRolesQuery, "")
	}

	var rows []contactRow
	err = repository.db.
		WithContext(ctx).
		Raw(`
			SELECT users.*,
				roles.role_name, roles.class_id, roles.class_name, roles.school, roles.child_name
			FROM (
				SELECT DISTINCT ON (user_id) * FROM (`+rolesQuery+`) all_roles
				WHERE user_id <> @me AND (@only_user = 0 OR user_id = @only_user)
				ORDER BY user_id, rank, class_id
			) roles
			JOIN users ON users.id = roles.user_id
			WHERE @pattern = '%%'
				OR (users.first_name || ' ' || users.last_name) ILIKE @pattern
				OR (users.last_name || ' ' || users.first_name) ILIKE @pattern
				OR roles.class_name ILIKE @pattern
				OR roles.school ILIKE @pattern
			ORDER BY users.last_name, users.first_name, users.id
			LIMIT @limit`,
			sql.Named("me", userID),
			sql.Named("only_user", onlyUserID),
			sql.Named("pattern", searchPattern(search)),
			sql.Named("limit", limit),
		).
		Scan(&rows).
		Error
	if err != nil {
		return nil, err
	}
	contacts := make([]Contact, len(rows))
	for i, row := range rows {
		contacts[i] = Contact{User: row.User, Role: row.role()}
	}
	return contacts, nil
}

func (repository *conversationRepository) ListRoles(
	ctx context.Context, userIDs []int64,
) (map[int64]Role, error) {
	roles := make(map[int64]Role, len(userIDs))
	if len(userIDs) == 0 {
		return roles, nil
	}
	rolesQuery := adminRolesQuery +
		" UNION ALL " + withClassFilter(treasurerRolesQuery, "") +
		" UNION ALL " + withClassFilter(parentRolesQuery, "")
	var rows []roleRow
	err := repository.db.
		WithContext(ctx).
		Raw(`
			SELECT DISTINCT ON (user_id)
				user_id, role_name, class_id, class_name, school, child_name
			FROM (`+rolesQuery+`) all_roles
			WHERE user_id IN @user_ids
			ORDER BY user_id, rank, class_id`,
			sql.Named("user_ids", userIDs),
		).
		Scan(&rows).
		Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		roles[row.UserID] = row.role()
	}
	return roles, nil
}

func withClassFilter(rolesQuery, classFilter string) string {
	return strings.Replace(rolesQuery, "%s", classFilter, 1)
}

func searchPattern(search string) string {
	return "%" + likeEscaper.Replace(strings.TrimSpace(search)) + "%"
}

func (repository *conversationRepository) ListDirectConversations(
	ctx context.Context, userID int64, search string,
) ([]DirectConversation, error) {
	conversations, err := gorm.G[model.Conversation](repository.db).
		Preload("UserLow", nil).
		Preload("UserHigh", nil).
		Where(`
			kind = @kind AND (user_low_id = @me OR user_high_id = @me) AND (
				SELECT first_name || ' ' || last_name || ' ' || first_name FROM users
				WHERE id = CASE WHEN user_low_id = @me THEN user_high_id ELSE user_low_id END
			) ILIKE @pattern`,
			sql.Named("kind", model.ConversationKindDirect),
			sql.Named("me", userID),
			sql.Named("pattern", searchPattern(search)),
		).
		Find(ctx)
	if err != nil {
		return nil, err
	}

	conversationIDs := make([]int64, len(conversations))
	for i, conversation := range conversations {
		conversationIDs[i] = conversation.ID
	}
	lastMessages, err := repository.listLastMessages(ctx, conversationIDs)
	if err != nil {
		return nil, err
	}
	unreadCounts, err := repository.countUnreadMessagesByConversation(ctx, conversationIDs, userID)
	if err != nil {
		return nil, err
	}

	directConversations := make([]DirectConversation, 0, len(conversations))
	for _, conversation := range conversations {
		directConversation := newDirectConversation(conversation, userID)
		directConversation.LastMessage = lastMessages[conversation.ID]
		directConversation.UnreadCount = unreadCounts[conversation.ID]
		directConversations = append(directConversations, directConversation)
	}
	slices.SortFunc(directConversations, func(first, second DirectConversation) int {
		return cmp.Or(
			lastActivityAt(second).Compare(lastActivityAt(first)),
			cmp.Compare(second.ID, first.ID),
		)
	})
	return directConversations, nil
}

func (repository *conversationRepository) GetDirectConversationBetween(
	ctx context.Context, userID, otherUserID int64,
) (*model.Conversation, error) {
	conversation, err := gorm.G[model.Conversation](repository.db).
		Where(
			"kind = ? AND user_low_id = ? AND user_high_id = ?",
			model.ConversationKindDirect, min(userID, otherUserID), max(userID, otherUserID),
		).
		First(ctx)
	if err != nil {
		return nil, err
	}
	return &conversation, nil
}

func (repository *conversationRepository) GetDirectConversation(
	ctx context.Context, id, userID int64,
) (*DirectConversation, error) {
	conversation, err := gorm.G[model.Conversation](repository.db).
		Preload("UserLow", nil).
		Preload("UserHigh", nil).
		Where(
			"id = @id AND kind = @kind AND (user_low_id = @me OR user_high_id = @me)",
			sql.Named("id", id),
			sql.Named("kind", model.ConversationKindDirect),
			sql.Named("me", userID),
		).
		First(ctx)
	if err != nil {
		return nil, err
	}
	directConversation := newDirectConversation(conversation, userID)
	return &directConversation, nil
}

func (repository *conversationRepository) CountAllUnreadMessages(
	ctx context.Context, userID int64,
) (int64, error) {
	var unreadCount int64
	err := repository.db.
		WithContext(ctx).
		Raw(`
			SELECT count(*) FROM messages
			JOIN conversations ON conversations.id = messages.conversation_id
			LEFT JOIN conversation_reads
				ON conversation_reads.conversation_id = conversations.id
				AND conversation_reads.user_id = @me
			WHERE messages.sender_id <> @me
			AND messages.id > COALESCE(conversation_reads.last_read_message_id, 0)
			AND (
				conversations.user_low_id = @me
				OR conversations.user_high_id = @me
				OR conversations.class_id IN (
					SELECT id FROM classes WHERE treasurer_id = @me
					UNION
					SELECT class_memberships.class_id FROM class_memberships
					JOIN child_parents ON child_parents.child_id = class_memberships.child_id
					WHERE class_memberships.joined_at IS NOT NULL AND child_parents.user_id = @me
				)
			)`,
			sql.Named("me", userID),
		).
		Scan(&unreadCount).
		Error
	return unreadCount, err
}

func (repository *conversationRepository) listLastMessages(
	ctx context.Context, conversationIDs []int64,
) (map[int64]*model.Message, error) {
	lastMessages := make(map[int64]*model.Message, len(conversationIDs))
	if len(conversationIDs) == 0 {
		return lastMessages, nil
	}
	var messages []model.Message
	err := repository.db.
		WithContext(ctx).
		Raw(`
			SELECT DISTINCT ON (conversation_id) * FROM messages
			WHERE conversation_id IN ?
			ORDER BY conversation_id, id DESC`,
			conversationIDs,
		).
		Scan(&messages).
		Error
	if err != nil {
		return nil, err
	}
	for i := range messages {
		lastMessages[messages[i].ConversationID] = &messages[i]
	}
	return lastMessages, nil
}

func (repository *conversationRepository) countUnreadMessagesByConversation(
	ctx context.Context, conversationIDs []int64, userID int64,
) (map[int64]int64, error) {
	unreadCounts := make(map[int64]int64, len(conversationIDs))
	if len(conversationIDs) == 0 {
		return unreadCounts, nil
	}
	var rows []struct{ ConversationID, UnreadCount int64 }
	err := repository.db.
		WithContext(ctx).
		Raw(`
			SELECT messages.conversation_id, count(*) AS unread_count FROM messages
			LEFT JOIN conversation_reads
				ON conversation_reads.conversation_id = messages.conversation_id
				AND conversation_reads.user_id = @me
			WHERE messages.conversation_id IN @conversation_ids
			AND messages.sender_id <> @me
			AND messages.id > COALESCE(conversation_reads.last_read_message_id, 0)
			GROUP BY messages.conversation_id`,
			sql.Named("me", userID),
			sql.Named("conversation_ids", conversationIDs),
		).
		Scan(&rows).
		Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		unreadCounts[row.ConversationID] = row.UnreadCount
	}
	return unreadCounts, nil
}

func newDirectConversation(conversation model.Conversation, userID int64) DirectConversation {
	otherParticipant := conversation.UserLow
	if *conversation.UserLowID == userID {
		otherParticipant = conversation.UserHigh
	}
	return DirectConversation{
		ID:               conversation.ID,
		OtherParticipant: *otherParticipant,
		CreatedAt:        conversation.CreatedAt,
	}
}

func lastActivityAt(directConversation DirectConversation) time.Time {
	if directConversation.LastMessage != nil {
		return directConversation.LastMessage.CreatedAt
	}
	return directConversation.CreatedAt
}
