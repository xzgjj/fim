package auth_test

import (
	"sync"
	"testing"

	"gorm.io/gorm/schema"

	"fim/app/auth/rpc/model"
)

// TestGormModelsDeclareMySQLColumnTypes guards the AutoMigrate regression where
// varchar fields lacked size tags and MySQL rejected unique keys on TEXT.
func TestGormModelsDeclareMySQLColumnTypes(t *testing.T) {
	accSchema, err := schema.Parse(&model.Account{}, &sync.Map{}, schema.NamingStrategy{})
	if err != nil {
		t.Fatalf("parse Account: %v", err)
	}
	accField := accSchema.FieldsByDBName["account"]
	if accField == nil || accField.DataType != schema.String && accField.DataType != "varchar(64)" {
		t.Fatalf("account field=%+v want varchar(64)", accField)
	}
	if accSchema.LookIndex("uk_account") == nil || accSchema.LookIndex("uk_user_id") == nil {
		t.Fatal("Account must declare unique indexes for uk_account/uk_user_id")
	}

	sessSchema, err := schema.Parse(&model.Session{}, &sync.Map{}, schema.NamingStrategy{})
	if err != nil {
		t.Fatalf("parse Session: %v", err)
	}
	hashField := sessSchema.FieldsByDBName["refresh_token_hash"]
	if hashField == nil || hashField.DataType != schema.String && hashField.DataType != "char(64)" {
		t.Fatalf("refresh_token_hash=%+v want size 64", hashField)
	}
	deviceField := sessSchema.FieldsByDBName["device_id"]
	if deviceField == nil || deviceField.DataType != schema.String && deviceField.DataType != "varchar(64)" {
		t.Fatalf("device_id=%+v want size 64", deviceField)
	}
}
