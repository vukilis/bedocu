package canon

type User struct {
	ID    int64   `json:"id"`
	Name  string  `json:"name"`
	Email *string `json:"email"`
}

type Role string

type ListAccessRow struct {
	User User  `json:"user"`
	Lvl  int64 `json:"lvl"`
}

type FindUserParams struct {
	Name string `json:"name"`
}

type GetStatsRow struct {
	Users int64 `json:"users"`
	Count int64 `json:"count"`
}

type GetOrderRow struct {
	ID    int64 `json:"id"`
	Total int64 `json:"total"`
}
