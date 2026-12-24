package seed

type Account struct {
	Username   string
	Password   string
	Privileges int
}

func Accounts() []Account {
	return []Account{
		{Username: "demo_admin", Password: "Admin2026!", Privileges: 1},
		{Username: "demo_ivan", Password: "Practice2026!"},
		{Username: "demo_masha", Password: "Practice2026!"},
		{Username: "demo_alex", Password: "Practice2026!"},
		{Username: "demo_olga", Password: "Practice2026!"},
		{Username: "demo_sasha", Password: "Practice2026!"},
	}
}
