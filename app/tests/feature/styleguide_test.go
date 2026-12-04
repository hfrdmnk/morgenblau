package feature_test

import (
	"testing"

	"go.laravel.com/laraveltest"

	"app/tests"
)

func TestTheStyleguideRendersInTheLocalEnvironment(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"APP_ENV": "local"}))

	client.Get("/__dev/styleguide").AssertOK().AssertInertia("Dev/Styleguide")
}

func TestTheStyleguideIsNotServedOutsideTheLocalEnvironment(t *testing.T) {
	client := tests.New(t)

	client.Get("/__dev/styleguide").AssertNotFound()
}
