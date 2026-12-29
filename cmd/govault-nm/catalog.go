package main

import (
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/txchen/govault/internal/vaultcore/api"
	"github.com/txchen/govault/internal/vaultcore/gen"
	"github.com/txchen/govault/internal/vaultcore/pending"
	"github.com/txchen/govault/internal/vaultcore/state"
	"github.com/txchen/govault/internal/vaultcore/totp"
	"github.com/txchen/govault/internal/vaultcore/uri"
)

var (
	errBadPage     = errors.New("only web pages can be saved")
	errNoPassword  = errors.New("nothing to save")
	errReadOnly    = errors.New("this item is read-only")
	errBadCategory = errors.New("unknown category")
)

// pendingPrefix marks the IDs of logins queued from the browser that the
// app has not uploaded yet.
const pendingPrefix = "pending:"

// item is what the extension may show of a vault item before the user
// asks for a value: no secrets.
type item struct {
	ID          string `json:"id"`
	Type        int    `json:"type"`
	Name        string `json:"name"`
	Subtitle    string `json:"subtitle,omitempty"`
	Username    string `json:"username,omitempty"`
	Host        string `json:"host,omitempty"`
	HasPassword bool   `json:"hasPassword,omitempty"`
	HasTOTP     bool   `json:"hasTotp,omitempty"`
	Reprompt    bool   `json:"reprompt,omitempty"`
	Favorite    bool   `json:"favorite,omitempty"`
	Pending     bool   `json:"pending,omitempty"`
}

// field is one value of an item. Keys name the standard fields, which the
// extension translates; custom fields carry their own Label.
type field struct {
	Key    string `json:"key"`
	Label  string `json:"label,omitempty"`
	Value  string `json:"value,omitempty"`
	Secret bool   `json:"secret"`
	// Blocked marks a secret the extension cannot have: the item asks
	// for the master password, or the organization hides it.
	Blocked bool `json:"blocked,omitempty"`
}

// visible reports an item the extension may offer: not in the trash and
// not archived.
func visible(c *state.Cipher) bool {
	return c != nil && c.DeletedDate == nil && c.ArchivedDate == nil
}

func isLogin(c *state.Cipher) bool {
	return visible(c) && c.Type == api.CipherTypeLogin && c.Login != nil
}

func pageMatches(c *state.Cipher, page string) bool {
	if !isLogin(c) {
		return false
	}
	for _, u := range c.Login.URIs {
		if uri.Matches(u.URI, u.Match, page, uri.MatchDomain) {
			return true
		}
	}
	return false
}

func nonEmpty(fields ...field) []field {
	out := make([]field, 0, len(fields))
	for _, f := range fields {
		if strings.TrimSpace(f.Value) != "" {
			out = append(out, f)
		}
	}
	return out
}

func joinNonEmpty(sep string, parts ...string) string {
	var kept []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, sep)
}

// fieldsOf lists c's values with their keys. A login's "totp" holds the
// seed; secret turns it into the current code.
func fieldsOf(c *state.Cipher) []field {
	var out []field
	switch {
	case c.Login != nil:
		l := c.Login
		out = nonEmpty(
			field{Key: "username", Value: l.Username},
			field{Key: "password", Value: l.Password, Secret: true},
			field{Key: "totp", Value: l.TOTP, Secret: true},
		)
		for i, u := range l.URIs {
			if strings.TrimSpace(u.URI) != "" {
				out = append(out, field{Key: "uri:" + strconv.Itoa(i), Value: u.URI})
			}
		}
	case c.Card != nil:
		k := c.Card
		expiry := ""
		if k.ExpMonth != "" || k.ExpYear != "" {
			expiry = joinNonEmpty("/", k.ExpMonth, k.ExpYear)
		}
		out = nonEmpty(
			field{Key: "cardholderName", Value: k.CardholderName},
			field{Key: "brand", Value: k.Brand},
			field{Key: "number", Value: k.Number, Secret: true},
			field{Key: "expiry", Value: expiry},
			field{Key: "code", Value: k.Code, Secret: true},
		)
	case c.Identity != nil:
		d := c.Identity
		out = nonEmpty(
			field{Key: "fullName", Value: joinNonEmpty(" ", d.Title, d.FirstName, d.MiddleName, d.LastName)},
			field{Key: "company", Value: d.Company},
			field{Key: "email", Value: d.Email},
			field{Key: "phone", Value: d.Phone},
			field{Key: "address", Value: joinNonEmpty(", ", d.Address1, d.Address2, d.Address3, joinNonEmpty(" ", d.PostalCode, d.City), d.State, d.Country)},
			field{Key: "username", Value: d.Username},
			field{Key: "ssn", Value: d.SSN, Secret: true},
			field{Key: "passportNumber", Value: d.PassportNumber, Secret: true},
			field{Key: "licenseNumber", Value: d.LicenseNumber, Secret: true},
		)
	case c.SSHKey != nil:
		k := c.SSHKey
		out = nonEmpty(
			field{Key: "publicKey", Value: k.PublicKey},
			field{Key: "fingerprint", Value: k.KeyFingerprint},
			field{Key: "privateKey", Value: k.PrivateKey, Secret: true},
		)
	default:
		for _, r := range c.RecordFields() {
			if r.Value != nil {
				out = append(out, nonEmpty(field{Key: r.Name, Value: *r.Value, Secret: r.Secret})...)
			}
		}
	}
	for i, f := range c.Fields {
		// Linked fields point at another field; booleans read as text.
		if f.LinkedID != nil || f.Type == 3 || strings.TrimSpace(f.Value) == "" {
			continue
		}
		out = append(out, field{Key: "field:" + strconv.Itoa(i), Label: f.Name, Value: f.Value, Secret: f.Type == 1})
	}
	if strings.TrimSpace(c.Notes) != "" {
		out = append(out, field{Key: "notes", Value: c.Notes, Secret: true})
	}
	return out
}

// blocked reports why the extension may not have f's value, or nil.
func blocked(c *state.Cipher, f field) error {
	if !f.Secret {
		return nil
	}
	if c.Reprompt == 1 {
		return errReprompt
	}
	if c.HidePassword && (f.Key == "password" || f.Key == "totp" || strings.HasPrefix(f.Key, "field:")) {
		return errHidden
	}
	return nil
}

func subtitle(c *state.Cipher) string {
	switch {
	case c.Login != nil:
		return c.Login.Username
	case c.Card != nil:
		n := strings.ReplaceAll(c.Card.Number, " ", "")
		if len(n) > 4 {
			n = "•••• " + n[len(n)-4:]
		} else {
			n = ""
		}
		return joinNonEmpty(" ", c.Card.Brand, n)
	case c.Identity != nil:
		return joinNonEmpty(" ", c.Identity.FirstName, c.Identity.LastName)
	case c.SSHKey != nil:
		return c.SSHKey.KeyFingerprint
	}
	return c.RecordSubtitle()
}

func summaryOf(c *state.Cipher, pendingIDs map[string]bool) item {
	it := item{
		ID: c.ID, Type: int(c.Type), Name: c.Name, Subtitle: subtitle(c),
		Reprompt: c.Reprompt == 1, Favorite: c.Favorite, Pending: pendingIDs[c.ID],
	}
	if c.Login != nil {
		it.Username = c.Login.Username
		it.HasPassword = c.Login.Password != "" && !c.HidePassword
		it.HasTOTP = strings.TrimSpace(c.Login.TOTP) != "" && !c.HidePassword
		for _, u := range c.Login.URIs {
			if h := uri.Hostname(u.URI); h != "" {
				it.Host = h
				break
			}
		}
	}
	return it
}

func sortByName(list []item) {
	slices.SortFunc(list, func(a, b item) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
}

// ciphersLocked is the vault as the extension sees it: the snapshot with
// the queued logins laid over it, and the IDs of those that are queued.
func (v *vault) ciphersLocked() ([]*state.Cipher, map[string]bool) {
	all := v.svc.AllCiphers()
	queued := map[string]bool{}
	index := make(map[string]int, len(all))
	for i, c := range all {
		index[c.ID] = i
	}
	for _, p := range v.pending {
		if p.ItemID != "" {
			i, ok := index[p.ItemID]
			if !ok || all[i].Login == nil {
				continue
			}
			cp := *all[i]
			l := *cp.Login
			l.Username, l.Password = p.Username, p.Password
			cp.Login = &l
			all[i] = &cp
			queued[cp.ID] = true
			continue
		}
		c := &state.Cipher{
			ID: pendingPrefix + p.ID, Type: api.CipherTypeLogin, Name: p.Name,
			Login: &state.Login{Username: p.Username, Password: p.Password, URIs: []state.LoginURI{{URI: p.URI}}},
		}
		all = append(all, c)
		queued[c.ID] = true
	}
	return all, queued
}

func (v *vault) findLocked(id string) (*state.Cipher, bool) {
	all, queued := v.ciphersLocked()
	for _, c := range all {
		if c.ID == id && visible(c) {
			return c, queued[id]
		}
	}
	return nil, false
}

// begin checks the vault is open and restarts its idle timer; the caller
// holds v.mu.
func (v *vault) beginLocked() error {
	if v.svc == nil {
		return errLocked
	}
	v.touchLocked()
	return nil
}

func (v *vault) collect(keep func(*state.Cipher) bool, limit int) ([]item, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.beginLocked(); err != nil {
		return nil, err
	}
	all, queued := v.ciphersLocked()
	out := []item{}
	for _, c := range all {
		if visible(c) && keep(c) {
			out = append(out, summaryOf(c, queued))
		}
	}
	sortByName(out)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// items lists the logins that match page, by name.
func (v *vault) items(page string) ([]item, error) {
	return v.collect(func(c *state.Cipher) bool { return pageMatches(c, page) }, 0)
}

// maxSearchResults bounds a search reply; a popup shows no more.
const maxSearchResults = 50

// search lists the items whose name, subtitle, username or URIs contain
// query, ignoring case, by name.
func (v *vault) search(query string) ([]item, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		if !v.unlocked() {
			return nil, errLocked
		}
		return []item{}, nil
	}
	contains := func(s string) bool { return strings.Contains(strings.ToLower(s), q) }
	return v.collect(func(c *state.Cipher) bool {
		if contains(c.Name) || contains(subtitle(c)) {
			return true
		}
		if c.Login != nil {
			for _, u := range c.Login.URIs {
				if contains(u.URI) {
					return true
				}
			}
		}
		return false
	}, maxSearchResults)
}

// browse lists one category: "favorites", "type:<n>", "folder:<id>" or
// "folder:" for items in no folder.
func (v *vault) browse(category string) ([]item, error) {
	var keep func(*state.Cipher) bool
	switch {
	case category == "favorites":
		keep = func(c *state.Cipher) bool { return c.Favorite }
	case strings.HasPrefix(category, "type:"):
		n, err := strconv.Atoi(strings.TrimPrefix(category, "type:"))
		if err != nil {
			return nil, errBadCategory
		}
		keep = func(c *state.Cipher) bool { return int(c.Type) == n }
	case strings.HasPrefix(category, "folder:"):
		id := strings.TrimPrefix(category, "folder:")
		keep = func(c *state.Cipher) bool {
			if id == "" {
				return c.FolderID == nil || *c.FolderID == ""
			}
			return c.FolderID != nil && *c.FolderID == id
		}
	default:
		return nil, errBadCategory
	}
	return v.collect(keep, 0)
}

type folderCount struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type overview struct {
	Favorites int            `json:"favorites"`
	Types     map[string]int `json:"types"`
	Folders   []folderCount  `json:"folders"`
	Pending   int            `json:"pending"`
}

// overview counts the items per category for the popup's menu.
func (v *vault) overview() (overview, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.beginLocked(); err != nil {
		return overview{}, err
	}
	all, _ := v.ciphersLocked()
	o := overview{Types: map[string]int{}, Pending: len(v.pending)}
	perFolder := map[string]int{}
	for _, c := range all {
		if !visible(c) {
			continue
		}
		o.Types[strconv.Itoa(int(c.Type))]++
		if c.Favorite {
			o.Favorites++
		}
		if c.FolderID != nil && *c.FolderID != "" {
			perFolder[*c.FolderID]++
		} else {
			perFolder[""]++
		}
	}
	for _, f := range v.svc.Folders() {
		o.Folders = append(o.Folders, folderCount{ID: f.ID, Name: f.Name, Count: perFolder[f.ID]})
	}
	slices.SortFunc(o.Folders, func(a, b folderCount) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	if n := perFolder[""]; n > 0 && len(o.Folders) > 0 {
		o.Folders = append(o.Folders, folderCount{ID: "", Count: n})
	}
	return o, nil
}

type detail struct {
	item
	Fields []field `json:"fields"`
}

// detail lists item's fields; secret values are left out and come one at
// a time through secret.
func (v *vault) detail(id string) (detail, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.beginLocked(); err != nil {
		return detail{}, err
	}
	c, isQueued := v.findLocked(id)
	if c == nil {
		return detail{}, errNotFound
	}
	d := detail{item: summaryOf(c, map[string]bool{id: isQueued}), Fields: []field{}}
	for _, f := range fieldsOf(c) {
		if f.Secret {
			f.Blocked = blocked(c, f) != nil
			f.Value = ""
		}
		d.Fields = append(d.Fields, f)
	}
	return d, nil
}

// secret returns one field of an item. Unless anyPage is set it does so
// only for a login that matches page, so a fill cannot read an item for a
// site other than the one it fills. anyPage is for copying from the
// popup, which the user starts in the extension's own window.
func (v *vault) secret(id, page, key string, anyPage bool) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.beginLocked(); err != nil {
		return "", err
	}
	c, _ := v.findLocked(id)
	if c == nil || (!anyPage && !pageMatches(c, page)) {
		return "", errNotFound
	}
	for _, f := range fieldsOf(c) {
		if f.Key != key {
			continue
		}
		if err := blocked(c, f); err != nil {
			return "", err
		}
		if key == "totp" {
			cfg, err := totp.ParseTOTP(f.Value)
			if err != nil {
				return "", err
			}
			code, _, _, err := totp.Generate(cfg, v.now())
			return code, err
		}
		return f.Value, nil
	}
	switch key {
	case "username", "password", "totp":
		// A login without this value: empty, so a fill leaves the field.
		if c.Login != nil {
			return "", nil
		}
	}
	return "", errBadField
}

// saveCheck tells the extension what saving username and password for
// page would do.
type saveCheck struct {
	// State is "known" when a login for page already has them, "changed"
	// when one has the username with another password, else "new".
	State string `json:"state"`
	Item  string `json:"item,omitempty"`
	Name  string `json:"name,omitempty"`
}

func (v *vault) check(page, username, password string) (saveCheck, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.beginLocked(); err != nil {
		return saveCheck{}, err
	}
	all, _ := v.ciphersLocked()
	var changed *state.Cipher
	for _, c := range all {
		if !pageMatches(c, page) || !strings.EqualFold(c.Login.Username, username) {
			continue
		}
		// A login the extension cannot read or change is not offered for
		// update; treat it as known.
		if c.Login.Password == password || c.HidePassword || c.ReadOnly || c.Reprompt == 1 {
			return saveCheck{State: "known"}, nil
		}
		if changed == nil {
			changed = c
		}
	}
	if changed != nil {
		return saveCheck{State: "changed", Item: changed.ID, Name: changed.Name}, nil
	}
	return saveCheck{State: "new", Name: siteName(page)}, nil
}

// siteName is a new login's name: the page's host without "www.".
func siteName(page string) string {
	return strings.TrimPrefix(uri.Hostname(page), "www.")
}

// save queues a new login for page or, with id, new credentials for that
// login, for the app to upload; the extension can fill them at once.
func (v *vault) save(page, username, password, id string) (string, error) {
	u, err := url.Parse(page)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", errBadPage
	}
	if password == "" {
		return "", errNoPassword
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.beginLocked(); err != nil {
		return "", err
	}
	l := pending.Login{Name: siteName(page), Username: username, Password: password, URI: u.Scheme + "://" + u.Host}
	if id != "" {
		c, _ := v.findLocked(id)
		if c == nil || !pageMatches(c, page) {
			return "", errNotFound
		}
		if c.ReadOnly || c.HidePassword {
			return "", errReadOnly
		}
		if queuedID, ok := strings.CutPrefix(id, pendingPrefix); ok {
			// Still queued: replace the queued login itself.
			l.Name, l.URI = c.Name, c.Login.URIs[0].URI
			if err := v.queue.Remove(queuedID); err != nil {
				return "", err
			}
		} else {
			l.ItemID, l.Name = id, c.Name
			// An earlier change to the same item that is still queued is
			// superseded.
			for _, p := range v.pending {
				if p.ItemID == id {
					if err := v.queue.Remove(p.ID); err != nil {
						return "", err
					}
				}
			}
		}
	}
	newID, err := v.queue.Add(v.svc, l)
	if err != nil {
		return "", err
	}
	queued, _ := v.queue.List(v.svc)
	v.pending = queued
	if l.ItemID != "" {
		return l.ItemID, nil
	}
	return pendingPrefix + newID, nil
}

// generateOptions are the generator settings the popup offers.
type generateOptions struct {
	Length         int  `json:"length"`
	Digits         int  `json:"digits"`
	Symbols        int  `json:"symbols"`
	AvoidAmbiguous bool `json:"avoidAmbiguous"`
	Words          bool `json:"words"`
}

// generate makes a password or, with Words, a passphrase. It needs no
// unlocked vault.
func generate(o generateOptions) (string, error) {
	if o.Words {
		n := min(max(o.Length, 3), 20)
		return gen.GeneratePassphrase(gen.PassphraseOptions{NumWords: n, Separator: "-", Capitalize: true, IncludeNum: o.Digits > 0})
	}
	length := min(max(o.Length, 8), 128)
	digits := min(max(o.Digits, 0), length/2)
	symbols := min(max(o.Symbols, 0), length/2)
	return gen.GeneratePassword(gen.PasswordOptions{
		Length: length, Uppercase: true, Lowercase: true,
		Numbers: digits > 0, MinNumbers: digits,
		Special: symbols > 0, MinSpecial: symbols,
		AvoidAmbiguous: o.AvoidAmbiguous,
	})
}

// formValues are the values that fill a payment or address form.
type formValues struct {
	Kind   string            `json:"kind"`
	Values map[string]string `json:"values"`
}

var errNotFillable = errors.New("only cards and identities fill forms")

// formValuesOf returns what a card or identity puts into a form, secrets
// included; the extension asks for them only when the user clicks Fill.
func (v *vault) formValuesOf(id string) (formValues, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.beginLocked(); err != nil {
		return formValues{}, err
	}
	c, _ := v.findLocked(id)
	if c == nil {
		return formValues{}, errNotFound
	}
	if c.Reprompt == 1 {
		return formValues{}, errReprompt
	}
	keep := func(kind string, m map[string]string) formValues {
		for k, val := range m {
			if strings.TrimSpace(val) == "" {
				delete(m, k)
			}
		}
		return formValues{Kind: kind, Values: m}
	}
	switch {
	case c.Card != nil:
		k := c.Card
		year := strings.TrimSpace(k.ExpYear)
		if len(year) == 2 {
			year = "20" + year
		}
		return keep("card", map[string]string{
			"name": k.CardholderName, "number": strings.ReplaceAll(k.Number, " ", ""),
			"expMonth": strings.TrimLeft(strings.TrimSpace(k.ExpMonth), "0"), "expYear": year,
			"code": k.Code, "brand": k.Brand,
		}), nil
	case c.Identity != nil:
		d := c.Identity
		return keep("identity", map[string]string{
			"title": d.Title, "firstName": d.FirstName, "middleName": d.MiddleName, "lastName": d.LastName,
			"fullName": joinNonEmpty(" ", d.FirstName, d.MiddleName, d.LastName),
			"company":  d.Company, "email": d.Email, "phone": d.Phone,
			"address1": d.Address1, "address2": d.Address2, "address3": d.Address3,
			"postalCode": d.PostalCode, "city": d.City, "state": d.State, "country": d.Country,
			"username": d.Username,
		}), nil
	}
	return formValues{}, errNotFillable
}
