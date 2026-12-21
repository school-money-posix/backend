package chat

import (
	"context"
	"database/sql"
	"strings"

	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

const maxCandidates = 50

// Each part lists people with their role; rank picks the most relevant one when a person has several.
// %s is where a part is limited to some classes.
const (
	adminPart = `SELECT u.id AS user_id, 'admin' AS role, 0 AS rank, NULL::bigint AS class_id, '' AS class_name, '' AS school, '' AS child_name
		FROM users u WHERE u.role = 'admin'`
	treasurerPart = `SELECT c.treasurer_id AS user_id, 'treasurer' AS role, 1 AS rank, c.id AS class_id, c.name AS class_name, c.school, '' AS child_name
		FROM classes c WHERE true %s`
	parentPart = `SELECT cp.user_id, 'parent', 2, c.id, c.name, c.school, ch.first_name
		FROM class_memberships cm
		JOIN classes c ON c.id = cm.class_id
		JOIN children ch ON ch.id = cm.child_id
		JOIN child_parents cp ON cp.child_id = ch.id
		WHERE cm.joined_at IS NOT NULL %s`

	myClasses = `AND c.id IN (
		SELECT id FROM classes WHERE treasurer_id = @me
		UNION
		SELECT cm2.class_id FROM class_memberships cm2 JOIN child_parents cp2 ON cp2.child_id = cm2.child_id
		WHERE cm2.joined_at IS NOT NULL AND cp2.user_id = @me)`
)

type contextRow struct {
	model.User `gorm:"embedded"`
	Role       Role `gorm:"column:context_role"`
	ClassID    *int64
	ClassName  string
	School     string
	ChildName  string
}

func (r contextRow) context() Context {
	return Context{Role: r.Role, ClassID: r.ClassID, ClassName: r.ClassName, School: r.School, ChildName: r.ChildName}
}

// Candidates are the people the user can start a conversation with, matched by name, class name or school.
// A parent or treasurer can write to the admins and to the treasurer and parents of their classes.
// An admin can write to treasurers only.
func (r *chatRepository) Candidates(ctx context.Context, userID int64, query string) ([]Candidate, error) {
	return r.candidates(ctx, userID, query, 0, maxCandidates)
}

func (r *chatRepository) CanStartDirect(ctx context.Context, userID, otherID int64) (bool, error) {
	if userID == otherID {
		return false, nil
	}
	found, err := r.candidates(ctx, userID, "", otherID, 1)
	return len(found) > 0, err
}

func (r *chatRepository) candidates(ctx context.Context, userID int64, query string, only int64, limit int) ([]Candidate, error) {
	admin, err := gorm.G[model.User](r.db).Where("id = ? AND role = ?", userID, model.RoleAdmin).Count(ctx, "*")
	if err != nil {
		return nil, err
	}
	people := adminPart + " UNION ALL " + sprintScope(treasurerPart, myClasses) + " UNION ALL " + sprintScope(parentPart, myClasses)
	if admin > 0 {
		people = sprintScope(treasurerPart, "")
	}

	like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.TrimSpace(query)) + "%"
	var rows []contextRow
	err = r.db.WithContext(ctx).Raw(`
		SELECT u.*, p.role AS context_role, p.class_id, p.class_name, p.school, p.child_name FROM (
			SELECT DISTINCT ON (user_id) * FROM (`+people+`) people
			WHERE user_id <> @me AND (@only = 0 OR user_id = @only)
			ORDER BY user_id, rank, class_id
		) p
		JOIN users u ON u.id = p.user_id
		WHERE (@like = '%%' OR (u.first_name || ' ' || u.last_name) ILIKE @like OR (u.last_name || ' ' || u.first_name) ILIKE @like
			OR p.class_name ILIKE @like OR p.school ILIKE @like)
		ORDER BY u.last_name, u.first_name, u.id
		LIMIT @limit`,
		sql.Named("me", userID), sql.Named("only", only), sql.Named("like", like), sql.Named("limit", limit),
	).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]Candidate, len(rows))
	for i, row := range rows {
		out[i] = Candidate{User: row.User, Context: row.context()}
	}
	return out, nil
}

// DescribeUsers says who each user is, the same for every viewer. Users who are neither an admin nor in a class are left out.
func (r *chatRepository) DescribeUsers(ctx context.Context, userIDs []int64) (map[int64]Context, error) {
	out := make(map[int64]Context, len(userIDs))
	if len(userIDs) == 0 {
		return out, nil
	}
	people := adminPart + " UNION ALL " + sprintScope(treasurerPart, "") + " UNION ALL " + sprintScope(parentPart, "")
	var rows []struct {
		UserID    int64
		Role      Role
		ClassID   *int64
		ClassName string
		School    string
		ChildName string
	}
	err := r.db.WithContext(ctx).Raw(`
		SELECT DISTINCT ON (user_id) user_id, role, class_id, class_name, school, child_name FROM (`+people+`) people
		WHERE user_id IN @ids
		ORDER BY user_id, rank, class_id`,
		sql.Named("ids", userIDs),
	).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.UserID] = Context{Role: row.Role, ClassID: row.ClassID, ClassName: row.ClassName, School: row.School, ChildName: row.ChildName}
	}
	return out, nil
}

func sprintScope(part, scope string) string {
	return strings.Replace(part, "%s", scope, 1)
}
