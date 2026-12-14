package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const apiURL = "https://api.scryfall.com"

type Card struct {
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	ManaCost        string            `json:"mana_cost"`
	TypeLine        string            `json:"type_line"`
	OracleText      string            `json:"oracle_text"`
	ColorIdentity   []string          `json:"color_identity"`
	SetName         string            `json:"set_name"`
	Set             string            `json:"set"`
	CollectorNumber string            `json:"collector_number"`
	Rarity          string            `json:"rarity"`
	CMC             float64           `json:"cmc"`
	Power           string            `json:"power"`
	Toughness       string            `json:"toughness"`
	ImageURIs       map[string]string `json:"image_uris"`
	CardFaces       []CardFace        `json:"card_faces"`
	Prices          map[string]string `json:"prices"`
	Legalities      map[string]string `json:"legalities"`
	Artist          string            `json:"artist"`
	FlavorText      string            `json:"flavor_text"`
	ReleasedAt      string            `json:"released_at"`
	Language        string            `json:"lang"`
	PrintsSearchURI string            `json:"prints_search_uri"`
	Prints          []Card            `json:"-"`
}
type CardFace struct {
	Name       string            `json:"name"`
	ManaCost   string            `json:"mana_cost"`
	TypeLine   string            `json:"type_line"`
	OracleText string            `json:"oracle_text"`
	ImageURIs  map[string]string `json:"image_uris"`
}

type CardPage struct {
	Data    []Card `json:"data"`
	HasMore bool   `json:"has_more"`
}
type PageData struct {
	Cards                        []Card
	Query, Color, Rarity         string
	Sets                         []CardSet
	ShowCards                    bool
	Page, TotalPages, TotalCards int
	FirstResult, LastResult      int
	PrevPage, NextPage           int
	HasPrevPage, HasNextPage     bool
	PerPage                      string
}
type SetPageData struct {
	Set    CardSet
	Cards  []Card
	Query  string
	Color  string
	Rarity string
}
type SetsPageData struct{ Sets []CardSet }
type CardSet struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	SetType   string `json:"set_type"`
	Released  string `json:"released_at"`
	Digital   bool   `json:"digital"`
	IconURI   string `json:"icon_svg_uri"`
	CardCount int    `json:"card_count"`
	CoverURI  string `json:"-"`
}
type SetList struct {
	Data []CardSet `json:"data"`
}
type ManaSymbol struct{ Code, URI string }
type Symbology struct {
	Data []struct {
		Symbol string `json:"symbol"`
		SVGURI string `json:"svg_uri"`
	} `json:"data"`
}

var symbolCache = struct {
	sync.RWMutex
	values map[string]string
}{values: make(map[string]string)}
var symbolToken = regexp.MustCompile(`\{[^}]+\}`)
var setCacheMu sync.Mutex
var setCache []CardSet
var setCoverMu sync.Mutex
var setCoverCache = make(map[string]string)
var setCoverTried = make(map[string]bool)

var client = &http.Client{Timeout: 15 * time.Second}
var pages = template.Must(template.New("pages").Funcs(template.FuncMap{
	"manaSymbols": func(cost string) []ManaSymbol {
		codes := symbolToken.FindAllString(cost, -1)
		out := make([]ManaSymbol, 0, len(codes))
		symbolCache.RLock()
		defer symbolCache.RUnlock()
		for _, code := range codes {
			out = append(out, ManaSymbol{Code: code, URI: symbolCache.values[code]})
		}
		return out
	},
	"legality": func(value string) string {
		switch value {
		case "legal":
			return "Légal"
		case "not_legal":
			return "Non légal"
		case "restricted":
			return "Restreint"
		case "banned":
			return "Banni"
		default:
			return value
		}
	},
}).ParseFiles("templates/index.html", "templates/set.html", "templates/sets.html", "templates/card.html", "templates/error.html"))

func callAPI(endpoint string, result any) (int, error) {
	req, err := http.NewRequest(http.MethodGet, apiURL+endpoint, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "Datadex/1.0 (Magic card browser)")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, nil
	}
	// Decode lit le JSON reçu et range les données dans la struct passée en paramètre.
	return resp.StatusCode, json.NewDecoder(resp.Body).Decode(result)
}

func loadManaSymbols() {
	symbolCache.RLock()
	loaded := len(symbolCache.values) > 0
	symbolCache.RUnlock()
	if loaded {
		return
	}
	var response Symbology
	status, err := callAPI("/symbology", &response)
	if err != nil || status != http.StatusOK {
		if err != nil {
			log.Printf("chargement des symboles de mana: %v", err)
		}
		return
	}
	values := make(map[string]string, len(response.Data))
	for _, symbol := range response.Data {
		values[symbol.Symbol] = symbol.SVGURI
	}
	symbolCache.Lock()
	symbolCache.values = values
	symbolCache.Unlock()
}

func getSets() ([]CardSet, error) {
	setCacheMu.Lock()
	defer setCacheMu.Unlock()
	if setCache != nil {
		return append([]CardSet(nil), setCache...), nil
	}
	var response SetList
	status, err := callAPI("/sets", &response)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("Scryfall a répondu %d pour les extensions", status)
	}
	for _, set := range response.Data {
		if !set.Digital && set.SetType != "token" && set.SetType != "promo" && set.SetType != "memorabilia" {
			setCache = append(setCache, set)
		}
	}
	sort.Slice(setCache, func(i, j int) bool { return setCache[i].Released > setCache[j].Released })
	return append([]CardSet(nil), setCache...), nil
}

func loadSetCovers(sets []CardSet) {
	for i := range sets {
		setCoverMu.Lock()
		cover := setCoverCache[sets[i].Code]
		tried := setCoverTried[sets[i].Code]
		if !tried {
			setCoverTried[sets[i].Code] = true
		}
		setCoverMu.Unlock()
		if !tried {
			if i > 0 {
				time.Sleep(100 * time.Millisecond)
			}
			query := url.Values{"q": {"game:paper set:" + sets[i].Code}, "order": {"edhrec"}, "unique": {"cards"}}
			var result CardPage
			status, err := callAPI("/cards/search?"+query.Encode(), &result)
			if err == nil && status == http.StatusOK && len(result.Data) > 0 {
				cover = result.Data[0].ImageURIs["art_crop"]
				if cover == "" && len(result.Data[0].CardFaces) > 0 {
					cover = result.Data[0].CardFaces[0].ImageURIs["art_crop"]
				}
				if cover != "" {
					setCoverMu.Lock()
					setCoverCache[sets[i].Code] = cover
					setCoverMu.Unlock()
				}
			} else if err != nil {
				log.Printf("chargement de l’illustration de l’extension %s: %v", sets[i].Code, err)
			}
		}
		sets[i].CoverURI = cover
	}
}

func getCards(search, color, rarity string) ([]Card, error) {
	parts := []string{"game:paper"}
	if strings.TrimSpace(search) != "" {
		parts = append(parts, `name:"`+strings.ReplaceAll(strings.TrimSpace(search), `"`, `\"`)+`"`)
	}
	if color != "" {
		parts = append(parts, "color:"+color)
	}
	if rarity != "" {
		parts = append(parts, "rarity:"+rarity)
	}
	baseQuery := url.Values{"q": {strings.Join(parts, " ")}, "order": {"name"}, "unique": {"cards"}}
	return searchCards(baseQuery, "")
}

func getSetCards(setCode, search, color, rarity string) ([]Card, error) {
	parts := []string{"game:paper", "set:" + setCode}

	if strings.TrimSpace(search) != "" {
		parts = append(parts, `name:"`+strings.ReplaceAll(strings.TrimSpace(search), `"`, `\"`)+`"`)
	}
	if color != "" {
		parts = append(parts, "color:"+color)
	}
	if rarity != "" {
		parts = append(parts, "rarity:"+rarity)
	}

	baseQuery := url.Values{
		"q":      {strings.Join(parts, " ")},
		"order":  {"collector"},
		"unique": {"cards"},
	}
	return searchCards(baseQuery, " pour l’extension "+setCode)
}

func searchCards(baseQuery url.Values, context string) ([]Card, error) {
	// Scryfall renvoie les résultats par pages : on les ajoute jusqu'à la dernière.
	var cards []Card
	for page := 1; ; page++ {
		query := url.Values{}
		for key, values := range baseQuery {
			query[key] = append([]string(nil), values...)
		}
		query.Set("page", strconv.Itoa(page))
		var result CardPage
		status, err := callAPI("/cards/search?"+query.Encode(), &result)
		if err != nil {
			return nil, err
		}
		if status == http.StatusNotFound && page == 1 {
			return []Card{}, nil
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("Scryfall a répondu %d%s", status, context)
		}
		cards = append(cards, result.Data...)
		if !result.HasMore {
			break
		}
	}
	return cards, nil
}
func getCard(id string) (Card, int, error) {
	var card Card
	status, err := callAPI("/cards/"+url.PathEscape(id), &card)
	return card, status, err
}

func getCardPrints(searchURI string) ([]Card, error) {
	parsed, err := url.Parse(searchURI)
	if err != nil || parsed.Host != "api.scryfall.com" || parsed.Scheme != "https" {
		return nil, fmt.Errorf("URL de variantes Scryfall invalide")
	}
	query := parsed.Query()
	query.Set("q", "("+query.Get("q")+") game:paper")
	query.Set("unique", "prints")
	query.Set("order", "released")
	query.Set("dir", "desc")
	parsed.RawQuery = query.Encode()
	var result CardPage
	status, err := callAPI(parsed.RequestURI(), &result)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("Scryfall a répondu %d pour les éditions", status)
	}
	return result.Data, nil
}
func showError(w http.ResponseWriter, status int, message string) {
	w.WriteHeader(status)
	if err := pages.ExecuteTemplate(w, "error.html", message); err != nil {
		log.Printf("rendu erreur: %v", err)
	}
}
func apiError(w http.ResponseWriter, err error) {
	log.Printf("erreur Scryfall: %v", err)
	showError(w, http.StatusBadGateway, "Les données Scryfall sont indisponibles. Réessaie dans un instant.")
}
func accueil(w http.ResponseWriter, r *http.Request) {
	search, color, rarity := strings.TrimSpace(r.URL.Query().Get("q")), r.URL.Query().Get("color"), r.URL.Query().Get("rarity")
	requestedPage, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if requestedPage < 1 {
		requestedPage = 1
	}
	pageSize, pageSizeLabel := parsePageSize(r.URL.Query().Get("per_page"))
	sets, setErr := getSets()
	if setErr != nil {
		log.Printf("chargement des extensions: %v", setErr)
	}
	showCards := search != "" || color != "" || rarity != "" || r.URL.Query().Get("per_page") != ""
	var cards []Card
	if showCards {
		loadManaSymbols()
		var err error
		cards, err = getCards(search, color, rarity)
		if err != nil {
			apiError(w, err)
			return
		}
	}
	totalCards := len(cards)
	cards, currentPage, totalPages, firstResult, lastResult := paginateCards(cards, requestedPage, pageSize)
	if len(sets) > 12 {
		sets = sets[:12]
	}
	loadSetCovers(sets)
	if err := pages.ExecuteTemplate(w, "index.html", PageData{
		Cards: cards, Query: search, Color: color, Rarity: rarity, Sets: sets, ShowCards: showCards,
		Page: currentPage, TotalPages: totalPages, TotalCards: totalCards,
		FirstResult: firstResult, LastResult: lastResult, PerPage: pageSizeLabel,
		PrevPage: currentPage - 1, NextPage: currentPage + 1,
		HasPrevPage: currentPage > 1, HasNextPage: currentPage < totalPages,
	}); err != nil {
		log.Printf("rendu accueil: %v", err)
	}
}

func extension(w http.ResponseWriter, r *http.Request) {
	code := strings.ToLower(r.PathValue("code"))
	sets, err := getSets()
	if err != nil {
		apiError(w, err)
		return
	}
	var selected *CardSet
	for i := range sets {
		if sets[i].Code == code {
			selected = &sets[i]
			break
		}
	}
	if selected == nil {
		showError(w, http.StatusNotFound, "Cette extension n’existe pas.")
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	color := r.URL.Query().Get("color")
	rarity := r.URL.Query().Get("rarity")
	cards, err := getSetCards(selected.Code, query, color, rarity)
	if err != nil {
		apiError(w, err)
		return
	}
	loadManaSymbols()
	if err := pages.ExecuteTemplate(w, "set.html", SetPageData{
		Set:    *selected,
		Cards:  cards,
		Query:  query,
		Color:  color,
		Rarity: rarity,
	}); err != nil {
		log.Printf("rendu extension %s: %v", code, err)
	}
}

func toutesExtensions(w http.ResponseWriter, _ *http.Request) {
	sets, err := getSets()
	if err != nil {
		apiError(w, err)
		return
	}
	if err := pages.ExecuteTemplate(w, "sets.html", SetsPageData{Sets: sets}); err != nil {
		log.Printf("rendu de la liste des extensions: %v", err)
	}
}

func fiche(w http.ResponseWriter, r *http.Request) {
	card, status, err := getCard(r.PathValue("id"))
	if err != nil {
		apiError(w, err)
		return
	}
	if status == http.StatusNotFound {
		showError(w, http.StatusNotFound, "Cette carte n'existe pas.")
		return
	}
	if status != http.StatusOK {
		apiError(w, fmt.Errorf("Scryfall a répondu %d", status))
		return
	}
	if card.PrintsSearchURI != "" {
		card.Prints, err = getCardPrints(card.PrintsSearchURI)
		if err != nil {
			log.Printf("chargement des éditions de %s: %v", card.Name, err)
		}
	}
	loadManaSymbols()
	if err := pages.ExecuteTemplate(w, "card.html", card); err != nil {
		log.Printf("rendu fiche: %v", err)
	}
}
func introuvable(w http.ResponseWriter, _ *http.Request) {
	showError(w, http.StatusNotFound, "Cette page n'existe pas.")
}

func parsePageSize(value string) (int, string) {
	switch value {
	case "50":
		return 50, value
	case "100":
		return 100, value
	case "all":
		return 0, "all"
	default:
		return 20, "20"
	}
}

func paginateCards(cards []Card, page, pageSize int) ([]Card, int, int, int, int) {
	total := len(cards)
	if total == 0 {
		return []Card{}, 1, 0, 0, 0
	}
	if pageSize <= 0 {
		return cards, 1, 1, 1, total
	}
	totalPages := (total + pageSize - 1) / pageSize
	if page < 1 {
		page = 1
	} else if page > totalPages {
		page = totalPages
	}
	start := (page - 1) * pageSize
	end := start + pageSize
	if end > total {
		end = total
	}
	return cards[start:end], page, totalPages, start + 1, end
}

func main() {
	// Chaque route associe une adresse du site à la fonction qui fabrique sa page.
	http.HandleFunc("/{$}", accueil)
	http.HandleFunc("/sets", toutesExtensions)
	http.HandleFunc("/set/{code}", extension)
	http.HandleFunc("/card/{id}", fiche)
	http.HandleFunc("/", introuvable)
	http.Handle("/static/", http.FileServer(http.Dir(".")))
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	log.Printf("Datadex Magic disponible sur http://localhost:%s", port)
	log.Fatal(http.ListenAndServe(":"+port, nil))
}
