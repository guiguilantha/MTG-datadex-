# Datadex Magic

Explorateur non officiel de cartes Magic: The Gathering utilisant l'[API Scryfall](https://scryfall.com/docs/api).

## Lancer le site

Depuis ce dossier :

```bash
go run .
```

Le site est disponible sur <http://localhost:8080>. Le port peut être changé avec `PORT=18080 go run .`.

La page d’accueil présente un carrousel des extensions récentes. Chaque extension ouvre son catalogue complet ; `/sets` affiche la liste complète des extensions papier. La recherche couvre les cartes papier et permet de filtrer par nom, couleur et rareté. Une fiche affiche le texte Oracle, l'édition, l'illustration, la rareté, les caractéristiques des créatures et le prix indicatif fourni par Scryfall lorsqu'il est disponible.

Les données et images sont fournies par Scryfall et restent soumises à leurs conditions d'utilisation.

## Repères avec les cours

Le projet reprend le même chemin que le Pokédex : Go reçoit une requête, appelle une API, range le JSON dans des structs, puis transmet les données à un template HTML.

- `Card`, `CardSet` et les autres structs de `main.go` décrivent les réponses JSON. Les tags `json:"..."` doivent reprendre les noms de l'API.
- `callAPI` envoie une requête HTTP et décode la réponse JSON dans la struct fournie.
- `accueil`, `extension` et `fiche` sont des fonctions de route. Elles récupèrent les paramètres de l’adresse, appellent les fonctions de données et exécutent un template.
- `templates/index.html`, `templates/set.html` et `templates/card.html` affichent les données avec `{{range}}`, `{{if}}` et les champs des structs.
- `showError` affiche `templates/error.html` avec le code HTTP adapté lorsqu’une page est introuvable ou que l’API ne répond pas.
- `static/style.css` contient les styles chargés par les pages HTML.
- `static/style.css` active une transition fluide entre les pages dans les navigateurs compatibles.

Les filtres, la pagination, le cache et les différents écrans sont des ajouts au parcours de base. Pour suivre le trajet d’une carte, commence dans la fonction de route, puis regarde la fonction qui appelle Scryfall, la struct `Card` et enfin le template correspondant.

## Modifier la pagination des recherches

La pagination concerne les résultats de recherche du catalogue sur la page d’accueil. Elle ne modifie pas les listes de cartes des pages d’extension. Le serveur Go découpe les résultats par page.

### Ajouter ou changer les tailles disponibles

Les choix visibles se trouvent dans `templates/index.html`, dans le menu `select` nommé `per_page` :

```html
<option value="20"{{if eq .PerPage "20"}} selected{{end}}>20 cartes</option>
<option value="50"{{if eq .PerPage "50"}} selected{{end}}>50 cartes</option>
<option value="100"{{if eq .PerPage "100"}} selected{{end}}>100 cartes</option>
<option value="all"{{if eq .PerPage "all"}} selected{{end}}>Toutes les cartes</option>
```

Pour ajouter une taille, ajoute une option avec sa valeur numérique, puis autorise cette même valeur dans `parsePageSize` de `main.go`. Cette fonction convertit le choix en nombre de cartes par page. La valeur spéciale `all` renvoie `0`, qui signifie « ne pas découper » dans `paginateCards`.

### Comment le découpage fonctionne

- `getCards` récupère toutes les pages de résultats renvoyées par Scryfall. C’est ce qui permet à « Toutes les cartes » d’inclure les résultats au-delà de la première page Scryfall.
- `accueil` lit les paramètres `q`, `color`, `rarity`, `page` et `per_page`, puis appelle `paginateCards`.
- `paginateCards` choisit les cartes à afficher et calcule le numéro de page et les positions de début et de fin.
- La structure `PageData` transmet ces valeurs au template. Si tu renommes un champ, mets à jour les utilisations correspondantes dans `templates/index.html`.
- Le bloc `.pagination` dans `templates/index.html` affiche les liens précédent/suivant en conservant la recherche, les filtres et la taille choisie. Son apparence est définie par `.pagination` et `.pagination-link` dans `static/style.css`.

Après toute modification de `main.go` ou des templates, redémarre le serveur Go pour charger les changements.
