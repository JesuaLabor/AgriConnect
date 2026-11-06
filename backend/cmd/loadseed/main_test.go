package main

import "testing"

func TestGuard(t *testing.T) {
	cases := []struct {
		name, uri, db       string
		drop, remote, force bool
		env                 string
		ok                  bool
	}{
		{"local loadtest", "mongodb://localhost:27017", "agriconnect_loadtest", false, false, false, "", true},
		{"real db name", "mongodb://localhost:27017", "agriconnect", false, false, false, "", false},
		{"drop real db even when forced", "mongodb://localhost:27017", "agriconnect", true, false, true, "", false},
		{"remote without flag", "mongodb+srv://u:p@cluster.example.net/", "x_loadtest", false, false, false, "", false},
		{"remote with flag", "mongodb+srv://u:p@cluster.example.net/", "x_loadtest", false, true, false, "", true},
		{"production", "mongodb://localhost:27017", "x_loadtest", false, false, false, "production", false},
		{"no uri", "", "x_loadtest", false, false, false, "", false},
	}
	for _, c := range cases {
		t.Setenv("APP_ENV", c.env)
		if err := guard(c.uri, c.db, c.drop, c.remote, c.force); (err == nil) != c.ok {
			t.Errorf("%s: err=%v, want ok=%v", c.name, err, c.ok)
		}
	}
}
