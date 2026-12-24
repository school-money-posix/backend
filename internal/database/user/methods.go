package user

import (
	"context"

	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/util"

	"gorm.io/gorm"
)

func (r *userRepository) Create(ctx context.Context, params CreateUserParams) (*model.User, error) {
	role := params.Role
	if role == "" {
		role = model.RoleUser
	}

	user := model.User{
		FirstName:    params.FirstName,
		LastName:     params.LastName,
		Email:        util.NormalizeEmail(params.Email),
		PasswordHash: params.PasswordHash,
		Role:         role,
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		account, err := ledger.New(tx).CreateAccount(ctx)
		if err != nil {
			return err
		}
		user.WalletAccountID = &account.ID
		return gorm.G[model.User](tx).Create(ctx, &user)
	})
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *userRepository) GetByEmail(ctx context.Context, email string) (*model.User, error) {
	user, err := gorm.G[model.User](r.db).Where("email = ?", util.NormalizeEmail(email)).First(ctx)
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *userRepository) GetByID(ctx context.Context, id int64) (*model.User, error) {
	user, err := gorm.G[model.User](r.db).Where("id = ?", id).First(ctx)
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *userRepository) SetRole(ctx context.Context, id int64, role model.Role) error {
	_, err := gorm.G[model.User](r.db).Where("id = ?", id).Update(ctx, "role", role)
	return err
}

func (r *userRepository) SetAvatarID(ctx context.Context, id int64, avatarID *string) (*string, error) {
	var old model.User
	err := gorm.G[model.User](r.db).Raw("UPDATE users SET avatar_id = ? WHERE id = ? RETURNING old.id, old.avatar_id", avatarID, id).Scan(ctx, &old)
	if err != nil {
		return nil, err
	}
	if old.ID == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return old.AvatarID, nil
}

func (r *userRepository) UpdateProfile(ctx context.Context, id int64, params UpdateProfileParams) (*model.User, error) {
	var updated model.User
	err := gorm.G[model.User](r.db).Raw(
		"UPDATE users SET first_name = ?, last_name = ?, email = ? WHERE id = ? RETURNING *",
		params.FirstName, params.LastName, util.NormalizeEmail(params.Email), id,
	).Scan(ctx, &updated)
	if err != nil {
		return nil, err
	}
	if updated.ID == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return &updated, nil
}

func (r *userRepository) SetExternalIBAN(ctx context.Context, id int64, iban string) (*model.User, error) {
	var updated model.User
	err := gorm.G[model.User](r.db).
		Raw("UPDATE users SET external_iban = ? WHERE id = ? RETURNING *", iban, id).
		Scan(ctx, &updated)
	if err != nil {
		return nil, err
	}
	if updated.ID == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return &updated, nil
}

func (r *userRepository) SetPasswordHash(ctx context.Context, id int64, passwordHash string) error {
	rows, err := gorm.G[model.User](r.db).Where("id = ?", id).Update(ctx, "password_hash", passwordHash)
	if err != nil {
		return err
	}
	if rows == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}
