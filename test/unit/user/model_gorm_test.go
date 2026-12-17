package user_test

import (
	"sync"
	"testing"

	"gorm.io/gorm/schema"

	"fim/app/user/rpc/model"
)

func TestUserGormModelDeclaresColumnTypesAndUniqueAccount(t *testing.T) {
	us, err := schema.Parse(&model.User{}, &sync.Map{}, schema.NamingStrategy{})
	if err != nil {
		t.Fatalf("parse User: %v", err)
	}
	for _, col := range []string{"account", "nickname", "signature", "created_at", "updated_at"} {
		if us.FieldsByDBName[col] == nil {
			t.Fatalf("missing column %s", col)
		}
	}
	if us.LookIndex("uk_account") == nil {
		t.Fatal("User must declare unique index uk_account to match 20_user.sql")
	}
	if us.LookIndex("idx_status") == nil {
		t.Fatal("User must declare idx_status to match 20_user.sql")
	}
}
