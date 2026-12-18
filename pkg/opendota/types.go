package opendota

// Hero and Item hold the subset of OpenDota constants fields the game uses.
type Hero struct {
	ID       uint   `json:"id"`
	Name     string `json:"localized_name"`
	ImageURL string `json:"img"`
	Type     string `json:"primary_attr"`
}
type Item struct {
	ID       uint   `json:"id"`
	Name     string `json:"dname"`
	ImageURL string `json:"img"`
}

type FetchHeroesResponse map[string]Hero // hero id -> hero
type FetchItemsResponse map[string]Item  // item key name -> item
