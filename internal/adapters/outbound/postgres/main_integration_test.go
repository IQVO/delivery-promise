//go:build integration

package postgres_test

import (
	"os"
	"testing"

	"github.com/claudioed/delivery-promise/internal/testing/kafkatest"
	"github.com/claudioed/delivery-promise/internal/testing/pgtest"
)

func TestMain(m *testing.M) {
	code := m.Run()
	pgtest.Shutdown()
	kafkatest.Shutdown()
	os.Exit(code)
}
