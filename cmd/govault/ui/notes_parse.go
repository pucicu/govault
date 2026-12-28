package ui

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/txchen/govault/internal/vaultcore/api"
)

// noteValue is one labelled value found in a note: "IBAN: DE00 …" gives
// the key "iban" and the value "DE00 …".
type noteValue struct {
	key   string
	value string
}

// noteKey reduces a label to the form the aliases use: lower case, German
// umlauts spelled out, and only letters and digits, so "Führerschein-Nr."
// and "fuehrerschein nr" match.
func noteKey(s string) string {
	s = strings.ToLower(s)
	s = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss", "é", "e", "è", "e", "ñ", "n", "ç", "c", "ã", "a", "á", "a", "í", "i", "ó", "o", "ú", "u").Replace(s)
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// noteValues reads "label: value" and "label = value" lines from notes, in
// order. Lines without a short label, and web addresses, are skipped.
func noteValues(notes string) []noteValue {
	var out []noteValue
	for _, line := range strings.Split(notes, "\n") {
		line = strings.TrimSpace(line)
		i := strings.IndexAny(line, ":=\t")
		// A web address has no label: its colon belongs to "://".
		if i <= 0 || strings.HasPrefix(line[i:], "://") {
			continue
		}
		label, value := line[:i], strings.TrimSpace(line[i+1:])
		if key := noteKey(label); key != "" && len([]rune(label)) <= 40 && value != "" {
			out = append(out, noteValue{key: key, value: value})
		}
	}
	return out
}

// noteTarget is a field of a draft that note values can fill.
type noteTarget struct {
	aliases []string
	get     func(d *EditDraft) string
	set     func(d *EditDraft, v string)
}

func target(get func(d *EditDraft) *string, aliases ...string) noteTarget {
	return noteTarget{
		aliases: aliases,
		get:     func(d *EditDraft) string { return *get(d) },
		set:     func(d *EditDraft, v string) { *get(d) = v },
	}
}

var (
	aliasFirstName  = []string{"Vorname", "Vornamen", "First name", "Given name", "Prénom", "Nombre"}
	aliasMiddleName = []string{"Zweiter Vorname", "Middle name"}
	aliasLastName   = []string{"Nachname", "Familienname", "Last name", "Surname", "Family name", "Nom", "Apellido", "Sobrenome"}
	aliasBirthDate  = []string{"Geburtsdatum", "Geboren", "Geb.", "Date of birth", "Birth date", "Birthday", "DOB", "Date de naissance", "Fecha de nacimiento"}
	aliasCountry    = []string{"Ausstellungsland", "Ausstellerland", "Issuing country", "Land", "Country", "Pays", "País"}
	aliasState      = []string{"Bundesland", "Issuing state", "State", "Region", "Kanton"}
	aliasIssued     = []string{"Ausstellungsdatum", "Ausgestellt am", "Ausgestellt", "Issue date", "Issued", "Date of issue", "Date de délivrance"}
	aliasExpires    = []string{"Gültig bis", "Ablaufdatum", "Läuft ab", "Expiration date", "Expiry date", "Expiry", "Expires", "Valid until", "Date d’expiration"}
	aliasAuthority  = []string{"Ausstellende Behörde", "Behörde", "Issuing authority", "Authority", "Autorité"}
	aliasPassword   = []string{"Passwort", "Kennwort", "Password", "Passwd", "PW", "PWD", "Pass", "Mot de passe", "Contraseña", "Senha", "Пароль"}
	aliasUsername   = []string{"Benutzername", "Benutzer", "Nutzername", "Username", "User", "Login", "Loginname", "Kennung", "Account", "Identifiant", "Usuario", "Usuário", "Логин"}
	aliasEmail      = []string{"E-Mail", "Email", "Mail", "E-Mail-Adresse", "Courriel", "Correo"}
	aliasPhone      = []string{"Telefon", "Telefonnummer", "Tel.", "Handy", "Mobil", "Phone", "Mobile", "Téléphone", "Teléfono"}
)

// noteTargets lists, for each type, the fields note values can fill and the
// labels that name them, the most specific first.
func noteTargets(t api.CipherType) []noteTarget {
	switch t {
	case api.CipherTypeLogin:
		return []noteTarget{
			target(func(d *EditDraft) *string { return &d.Username }, append(aliasUsername, aliasEmail...)...),
			target(func(d *EditDraft) *string { return &d.Password }, aliasPassword...),
			target(func(d *EditDraft) *string { return &d.TOTP }, "TOTP", "OTP", "2FA", "TOTP secret", "OTP secret", "Authenticator", "Authenticator key", "Einmalpasswort"),
		}
	case api.CipherTypeCard:
		return []noteTarget{
			target(func(d *EditDraft) *string { return &d.Cardholder }, "Karteninhaber", "Inhaber", "Name auf der Karte", "Cardholder", "Card holder", "Name on card", "Titulaire"),
			target(func(d *EditDraft) *string { return &d.Brand }, "Marke", "Kartentyp", "Kartenart", "Brand", "Card type", "Type de carte"),
			target(func(d *EditDraft) *string { return &d.CardNumber }, "Kartennummer", "Kreditkartennummer", "Card number", "Card no", "Number", "Nummer", "Numéro de carte", "Número de tarjeta"),
			target(func(d *EditDraft) *string { return &d.CardCode }, "CVC", "CVV", "CVV2", "CVC2", "Prüfnummer", "Prüfziffer", "Sicherheitscode", "Security code", "Kartenprüfnummer"),
		}
	case api.CipherTypeIdentity:
		return []noteTarget{
			target(func(d *EditDraft) *string { return &d.IdentTitle }, "Anrede", "Titel", "Title"),
			target(func(d *EditDraft) *string { return &d.FirstName }, aliasFirstName...),
			target(func(d *EditDraft) *string { return &d.MiddleName }, aliasMiddleName...),
			target(func(d *EditDraft) *string { return &d.LastName }, aliasLastName...),
			target(func(d *EditDraft) *string { return &d.Company }, "Firma", "Unternehmen", "Arbeitgeber", "Company", "Organization", "Organisation", "Société", "Empresa"),
			target(func(d *EditDraft) *string { return &d.Email }, aliasEmail...),
			target(func(d *EditDraft) *string { return &d.Phone }, aliasPhone...),
			target(func(d *EditDraft) *string { return &d.Address1 }, "Straße", "Strasse", "Adresse", "Anschrift", "Address", "Street", "Dirección", "Endereço"),
			target(func(d *EditDraft) *string { return &d.City }, "Ort", "Stadt", "Wohnort", "City", "Town", "Ville", "Ciudad", "Cidade"),
			target(func(d *EditDraft) *string { return &d.State }, "Bundesland", "State", "Province", "Region", "Kanton"),
			target(func(d *EditDraft) *string { return &d.PostalCode }, "PLZ", "Postleitzahl", "ZIP", "ZIP code", "Postal code", "Postcode", "Code postal", "Código postal", "CEP"),
			target(func(d *EditDraft) *string { return &d.Country }, "Land", "Staat", "Country", "Pays", "País"),
			target(func(d *EditDraft) *string { return &d.IdentUser }, aliasUsername...),
			target(func(d *EditDraft) *string { return &d.SSN }, "Sozialversicherungsnummer", "SV-Nummer", "Rentenversicherungsnummer", "SSN", "Social security number", "Numéro de sécurité sociale"),
			target(func(d *EditDraft) *string { return &d.Passport }, "Reisepassnummer", "Passnummer", "Reisepass", "Passport number", "Passport"),
			target(func(d *EditDraft) *string { return &d.License }, "Führerscheinnummer", "Führerschein", "License number", "Licence number", "Driver’s license", "Drivers license"),
		}
	case api.CipherTypeBankAccount:
		return []noteTarget{
			target(func(d *EditDraft) *string { return &d.BankAccount.BankName }, "Bank", "Bankname", "Name der Bank", "Kreditinstitut", "Institut", "Bank name", "Banque", "Banco"),
			target(func(d *EditDraft) *string { return &d.BankAccount.NameOnAccount }, "Kontoinhaber", "Inhaber", "Account holder", "Name on account", "Holder", "Titulaire", "Titular"),
			target(func(d *EditDraft) *string { return &d.BankAccount.AccountType }, "Kontoart", "Kontotyp", "Account type", "Type de compte"),
			target(func(d *EditDraft) *string { return &d.BankAccount.AccountNumber }, "Kontonummer", "Konto-Nr.", "Kto.-Nr.", "Konto", "Account number", "Account no", "Numéro de compte", "Número de cuenta"),
			target(func(d *EditDraft) *string { return &d.BankAccount.RoutingNumber }, "BLZ", "Bankleitzahl", "Routing number", "Routing", "ABA", "Sort code"),
			target(func(d *EditDraft) *string { return &d.BankAccount.BranchNumber }, "Filialnummer", "Filiale", "Branch number", "Branch"),
			target(func(d *EditDraft) *string { return &d.BankAccount.Pin }, "PIN", "PIN-Nummer", "Geheimzahl", "PIN code"),
			target(func(d *EditDraft) *string { return &d.BankAccount.SwiftCode }, "BIC", "SWIFT", "SWIFT code", "SWIFT/BIC", "BIC/SWIFT"),
			target(func(d *EditDraft) *string { return &d.BankAccount.IBAN }, "IBAN"),
			target(func(d *EditDraft) *string { return &d.BankAccount.BankContactPhone }, append([]string{"Bank-Telefon", "Hotline", "Bank phone", "Bank contact phone"}, aliasPhone...)...),
		}
	case api.CipherTypeDriversLicense:
		return []noteTarget{
			target(func(d *EditDraft) *string { return &d.DriversLicense.FirstName }, aliasFirstName...),
			target(func(d *EditDraft) *string { return &d.DriversLicense.MiddleName }, aliasMiddleName...),
			target(func(d *EditDraft) *string { return &d.DriversLicense.LastName }, aliasLastName...),
			target(func(d *EditDraft) *string { return &d.DriversLicense.DateOfBirth }, aliasBirthDate...),
			target(func(d *EditDraft) *string { return &d.DriversLicense.LicenseNumber }, "Führerscheinnummer", "Führerschein-Nr.", "License number", "Licence number", "Number", "Nummer", "Numéro de permis"),
			target(func(d *EditDraft) *string { return &d.DriversLicense.IssuingCountry }, aliasCountry...),
			target(func(d *EditDraft) *string { return &d.DriversLicense.IssuingState }, aliasState...),
			target(func(d *EditDraft) *string { return &d.DriversLicense.IssueDate }, aliasIssued...),
			target(func(d *EditDraft) *string { return &d.DriversLicense.ExpirationDate }, aliasExpires...),
			target(func(d *EditDraft) *string { return &d.DriversLicense.IssuingAuthority }, aliasAuthority...),
			target(func(d *EditDraft) *string { return &d.DriversLicense.LicenseClass }, "Klasse", "Klassen", "Führerscheinklasse", "Führerscheinklassen", "Class", "Category", "Categories", "Catégorie"),
		}
	case api.CipherTypePassport:
		return []noteTarget{
			target(func(d *EditDraft) *string { return &d.PassportDoc.Surname }, aliasLastName...),
			target(func(d *EditDraft) *string { return &d.PassportDoc.GivenName }, aliasFirstName...),
			target(func(d *EditDraft) *string { return &d.PassportDoc.DateOfBirth }, aliasBirthDate...),
			target(func(d *EditDraft) *string { return &d.PassportDoc.Sex }, "Geschlecht", "Sex", "Gender", "Sexe", "Sexo"),
			target(func(d *EditDraft) *string { return &d.PassportDoc.BirthPlace }, "Geburtsort", "Place of birth", "Birthplace", "Lieu de naissance", "Lugar de nacimiento"),
			target(func(d *EditDraft) *string { return &d.PassportDoc.Nationality }, "Staatsangehörigkeit", "Nationalität", "Nationality", "Citizenship", "Nationalité", "Nacionalidad"),
			target(func(d *EditDraft) *string { return &d.PassportDoc.IssuingCountry }, aliasCountry...),
			target(func(d *EditDraft) *string { return &d.PassportDoc.PassportNumber }, "Passnummer", "Reisepassnummer", "Pass-Nr.", "Dokumentennummer", "Passport number", "Passport no", "Number", "Nummer", "Numéro de passeport"),
			target(func(d *EditDraft) *string { return &d.PassportDoc.PassportType }, "Passtyp", "Typ", "Passport type", "Type"),
			target(func(d *EditDraft) *string { return &d.PassportDoc.NationalIdentificationNumber }, "Personalausweisnummer", "Ausweisnummer", "National ID", "National identification number", "ID number"),
			target(func(d *EditDraft) *string { return &d.PassportDoc.IssuingAuthority }, aliasAuthority...),
			target(func(d *EditDraft) *string { return &d.PassportDoc.IssueDate }, aliasIssued...),
			target(func(d *EditDraft) *string { return &d.PassportDoc.ExpirationDate }, aliasExpires...),
		}
	}
	return nil
}

var (
	webAddress = regexp.MustCompile(`(?i)\bhttps?://[^\s<>"]+`)
	ibanText   = regexp.MustCompile(`\b[A-Z]{2}[0-9]{2}(?: ?[A-Z0-9]{4}){2,7}(?: ?[A-Z0-9]{1,4})?\b`)
	expiryText = regexp.MustCompile(`^\s*(\d{1,2})\s*[/.\-]\s*(\d{2}|\d{4})\s*$`)
	sshPrivate = regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----`)
	sshPublic  = regexp.MustCompile(`(?m)^\s*((?:ssh-(?:ed25519|rsa|dss)|ecdsa-sha2-nistp(?:256|384|521)|sk-ssh-ed25519@openssh\.com) AAAA[A-Za-z0-9+/=]+(?: [^\r\n]*)?)\s*$`)
	sshFinger  = regexp.MustCompile(`\bSHA256:[A-Za-z0-9+/]{43}=?`)
)

// suggestFromNotes fills empty fields of d's type from notes and from
// fields, the item's custom fields, and returns how many it filled. A
// label's value goes to the first field whose aliases name it; a field
// takes the value of its most specific alias. The notes stay as they are.
func suggestFromNotes(d *EditDraft, notes string, fields []EditFieldDraft) int {
	values := noteValues(notes)
	for _, f := range fields {
		if k := noteKey(f.Name); k != "" && strings.TrimSpace(f.Value) != "" {
			values = append(values, noteValue{key: k, value: strings.TrimSpace(f.Value)})
		}
	}
	used := make([]bool, len(values))
	filled := 0
	for _, t := range noteTargets(d.Type) {
		if t.get(d) != "" {
			continue
		}
	aliases:
		for _, alias := range t.aliases {
			k := noteKey(alias)
			for i, v := range values {
				if !used[i] && v.key == k {
					t.set(d, v.value)
					used[i] = true
					filled++
					break aliases
				}
			}
		}
	}
	filled += suggestExpiry(d, values, used)
	filled += suggestUnlabelled(d, notes)
	return filled
}

// suggestExpiry fills a card's expiry month and year from a value such as
// "12/27" or "12/2027".
func suggestExpiry(d *EditDraft, values []noteValue, used []bool) int {
	if d.Type != api.CipherTypeCard || d.ExpMonth != "" || d.ExpYear != "" {
		return 0
	}
	for _, alias := range append([]string{"Ablauf", "Gültig", "Exp"}, aliasExpires...) {
		k := noteKey(alias)
		for i, v := range values {
			if used[i] || v.key != k {
				continue
			}
			m := expiryText.FindStringSubmatch(v.value)
			if m == nil {
				continue
			}
			month, err := strconv.Atoi(m[1])
			if err != nil || month < 1 || month > 12 {
				continue
			}
			year := m[2]
			if len(year) == 2 {
				year = "20" + year
			}
			d.ExpMonth, d.ExpYear = strconv.Itoa(month), year
			used[i] = true
			return 2
		}
	}
	return 0
}

// suggestUnlabelled takes values that are clear without a label: web
// addresses for a login, an IBAN for a bank account and keys for an SSH
// key.
func suggestUnlabelled(d *EditDraft, notes string) int {
	filled := 0
	switch d.Type {
	case api.CipherTypeLogin:
		if len(d.URIs) <= 1 && (len(d.URIs) == 0 || d.URIs[0].URI == "") {
			var uris []EditURIDraft
			for _, u := range webAddress.FindAllString(notes, -1) {
				u = strings.TrimRight(u, ".,;)")
				uris = append(uris, EditURIDraft{URI: u})
			}
			if len(uris) > 0 {
				d.URIs = uris
				filled += len(uris)
			}
		}
	case api.CipherTypeBankAccount:
		if d.BankAccount.IBAN == "" {
			if iban := ibanText.FindString(notes); iban != "" {
				d.BankAccount.IBAN = iban
				filled++
			}
		}
	case api.CipherTypeSSHKey:
		if d.SSHPrivate == "" {
			if k := sshPrivate.FindString(notes); k != "" {
				d.SSHPrivate = k
				filled++
			}
		}
		if d.SSHPublic == "" {
			if m := sshPublic.FindStringSubmatch(notes); m != nil {
				d.SSHPublic = strings.TrimSpace(m[1])
				filled++
			}
		}
		if d.SSHFinger == "" {
			if f := sshFinger.FindString(notes); f != "" {
				d.SSHFinger = f
				filled++
			}
		}
	}
	return filled
}
