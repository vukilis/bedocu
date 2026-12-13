package eng

// Same fields as canon.User, other json tags.
type User struct {
	ID    int64   `json:"ID"`
	Name  string  `json:"Name"`
	Email *string `json:"Email"`
}

type Role string

type ListAccessRow struct {
	User User  `json:"user"`
	Lvl  int64 `json:"lvl"`
}

type FindUserParams struct {
	Name string
}

type GetStatsRow struct {
	Users int64       `json:"users"`
	Count interface{} `json:"count"`
}

type GetOrderRow struct {
	ID  int64 `json:"id"`
	Sum int64 `json:"sum"`
}
