package user_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"school-money-posix/backend/internal/database/dbtest"
	"school-money-posix/backend/internal/database/user"
	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

func TestMain(m *testing.M) {
	dbtest.Main(m)
}

func TestUpdateProfileSavesNormalizedEmail(t *testing.T) {
	repo := user.NewUserRepository(dbtest.DB(t))
	ann := createUser(t, repo)
	avatar := "avatar-1"
	if _, err := repo.SetAvatarID(t.Context(), ann.ID, &avatar); err != nil {
		t.Fatalf("SetAvatarID: %v", err)
	}

	updated, err := repo.UpdateProfile(t.Context(), ann.ID, user.UpdateProfileParams{FirstName: "Anna", LastName: "Kowalska", Email: " Anna.K@Example.COM "})
	if err != nil {
		t.Fatalf("UpdateProfile: %v", err)
	}

	want := *ann
	want.FirstName, want.LastName, want.Email, want.AvatarID = "Anna", "Kowalska", "anna.k@example.com", &avatar
	assertUser(t, "UpdateProfile", updated, want)
	got, err := repo.GetByID(t.Context(), ann.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	assertUser(t, "GetByID", got, want)
}

func TestUpdateProfileKeepsOwnEmail(t *testing.T) {
	repo := user.NewUserRepository(dbtest.DB(t))
	ann := createUser(t, repo)

	updated, err := repo.UpdateProfile(t.Context(), ann.ID, user.UpdateProfileParams{FirstName: "Anna", LastName: "Nowak", Email: ann.Email})
	if err != nil {
		t.Fatalf("UpdateProfile with own email: %v", err)
	}
	if updated.Email != ann.Email || updated.FirstName != "Anna" {
		t.Fatalf("UpdateProfile = %+v, want first name Anna and email %q", updated, ann.Email)
	}
}

func TestUpdateProfileWithTakenEmail(t *testing.T) {
	repo := user.NewUserRepository(dbtest.DB(t))
	ann, ben := createUser(t, repo), createUser(t, repo)

	_, err := repo.UpdateProfile(t.Context(), ben.ID, user.UpdateProfileParams{FirstName: "Ben", LastName: "Nowak", Email: " " + ann.Email + " "})
	if !errors.Is(err, gorm.ErrDuplicatedKey) {
		t.Fatalf("UpdateProfile with taken email error = %v, want %v", err, gorm.ErrDuplicatedKey)
	}

	got, err := repo.GetByID(t.Context(), ben.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	assertUser(t, "GetByID after failed UpdateProfile", got, *ben)
}

func TestUpdateProfileOfMissingUser(t *testing.T) {
	repo := user.NewUserRepository(dbtest.DB(t))

	_, err := repo.UpdateProfile(t.Context(), 999, user.UpdateProfileParams{FirstName: "Anna", LastName: "Nowak", Email: "anna@example.com"})
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("UpdateProfile on missing User error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
}

func TestSetPasswordHashChangesOnlyTheHash(t *testing.T) {
	repo := user.NewUserRepository(dbtest.DB(t))
	ann, ben := createUser(t, repo), createUser(t, repo)

	if err := repo.SetPasswordHash(t.Context(), ann.ID, "new-hash"); err != nil {
		t.Fatalf("SetPasswordHash: %v", err)
	}

	want := *ann
	want.PasswordHash = "new-hash"
	for _, u := range []model.User{want, *ben} {
		got, err := repo.GetByID(t.Context(), u.ID)
		if err != nil {
			t.Fatalf("GetByID: %v", err)
		}
		assertUser(t, "GetByID after SetPasswordHash", got, u)
	}
}

func TestSetPasswordHashOfMissingUser(t *testing.T) {
	repo := user.NewUserRepository(dbtest.DB(t))

	if err := repo.SetPasswordHash(t.Context(), 999, "new-hash"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("SetPasswordHash on missing User error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
}

func TestSetExternalIBANReplacesThePreviousOne(t *testing.T) {
	repo := user.NewUserRepository(dbtest.DB(t))
	ann, ben := createUser(t, repo), createUser(t, repo)
	if ann.ExternalIBAN != nil {
		t.Fatalf("new User external IBAN = %q, want none", *ann.ExternalIBAN)
	}

	want := *ann
	for _, iban := range []string{"PL61109010140000071219812874", "PL27114020040000300201355387"} {
		updated, err := repo.SetExternalIBAN(t.Context(), ann.ID, iban)
		if err != nil {
			t.Fatalf("SetExternalIBAN: %v", err)
		}
		want.ExternalIBAN = &iban
		assertUser(t, "SetExternalIBAN", updated, want)
	}

	for _, u := range []model.User{want, *ben} {
		got, err := repo.GetByID(t.Context(), u.ID)
		if err != nil {
			t.Fatalf("GetByID: %v", err)
		}
		assertUser(t, "GetByID after SetExternalIBAN", got, u)
	}
}

func TestSetExternalIBANOfMissingUser(t *testing.T) {
	repo := user.NewUserRepository(dbtest.DB(t))

	if _, err := repo.SetExternalIBAN(t.Context(), 999, "PL61109010140000071219812874"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("SetExternalIBAN on missing User error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
}

var users int

func createUser(t *testing.T, repo user.UserRepository) *model.User {
	t.Helper()
	users++
	u, err := repo.Create(t.Context(), user.CreateUserParams{
		FirstName:    "First",
		LastName:     "Last",
		Email:        fmt.Sprintf("user%d@example.com", users),
		PasswordHash: "hash",
	})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	return u
}

func assertUser(t *testing.T, call string, got *model.User, want model.User) {
	t.Helper()
	if !reflect.DeepEqual(*got, want) {
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(want)
		t.Fatalf("%s = %s, want %s", call, g, w)
	}
}
