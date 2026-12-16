package csvimport

import (
	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/customfield"
)

// The header names SuggestMapping recognises, in the languages of the 12 locales (English, German,
// French, Spanish, Italian, Swedish, Finnish, Norwegian, Danish, Dutch): data, compared folded (fold),
// so "E-Mail", "e-mail" and "EMAIL" are one. A name for a person's or an organisation's name or country
// that says neither ("Name", "Land") is in the generic lists: the person's in a people or leads import,
// the organisation's in an organisations import (docs/proposals/inbound.md §3, convention).
var (
	genericName = []string{
		"name", "full name", "fullname", "contact", "contact name", "vollständiger name", "kontakt", "kontaktname",
		"nom complet", "nombre completo", "nome completo", "fullständigt namn", "namn", "kontaktperson",
		"koko nimi", "nimi", "yhteyshenkilö", "fullt navn", "navn", "volledige naam", "naam", "contactpersoon", "fulde navn",
	}
	genericCountry = []string{
		"country", "country code", "land", "länderkennung", "pays", "país", "paese", "nazione", "maa", "landcode",
	}
	synonyms = map[Target][]string{
		PersonEmail: {
			"email", "e-mail", "mail", "email address", "e-mail address", "e-mail-adresse", "emailadresse", "mailadresse",
			"courriel", "adresse e-mail", "adresse mail", "adresse électronique", "correo", "correo electrónico",
			"dirección de correo", "posta elettronica", "indirizzo email", "indirizzo e-mail", "e-post", "e-postadress",
			"epost", "sähköposti", "sähköpostiosoite", "e-postadresse", "e-mailadres", "mailadres", "work email",
		},
		PersonFirstName: {
			"first name", "firstname", "given name", "forename", "vorname", "prénom", "nombre", "nome", "förnamn",
			"etunimi", "fornavn", "voornaam", "roepnaam",
		},
		PersonLastName: {
			"last name", "lastname", "surname", "family name", "nachname", "familienname", "nom", "nom de famille",
			"apellido", "apellidos", "cognome", "efternamn", "sukunimi", "etternavn", "achternaam", "efternavn",
		},
		PersonPhone: {
			"phone", "phone number", "telephone", "mobile", "mobile phone", "cell", "tel", "telefon", "telefonnummer",
			"handy", "mobil", "mobilnummer", "téléphone", "numéro de téléphone", "portable", "teléfono", "móvil",
			"telefono", "cellulare", "numero di telefono", "puhelin", "puhelinnumero", "matkapuhelin", "telefoon",
			"telefoonnummer", "mobiel", "mobiltelefon",
		},
		PersonTitle: {
			"title", "job title", "position", "role", "jobtitel", "berufsbezeichnung", "funktion", "titre", "poste",
			"fonction", "cargo", "puesto", "titolo", "ruolo", "mansione", "titel", "befattning", "roll", "titteli",
			"tehtävä", "asema", "stilling", "stillingsbetegnelse", "functie", "functietitel",
		},
		OrganisationName: {
			"company", "company name", "organisation", "organization", "organisation name", "organization name",
			"account", "account name", "firma", "firmenname", "unternehmen", "société", "entreprise", "empresa",
			"compañía", "azienda", "società", "ditta", "företag", "yritys", "organisaatio", "bedrift", "selskap",
			"bedrijf", "bedrijfsnaam", "organisatie", "virksomhed",
		},
		OrganisationDomain: {
			"domain", "website", "web", "url", "homepage", "company domain", "company website", "domäne", "webseite",
			"internetseite", "site web", "site internet", "domaine", "sitio web", "dominio", "sito web", "webbplats",
			"domän", "verkkosivusto", "kotisivu", "verkkotunnus", "nettside", "domene", "hjemmeside", "websted",
			"domæne", "webadres",
		},
		OrganisationCountry: {
			"company country", "organisation country", "organization country", "firmenland", "pays de la société",
			"país de la empresa", "paese dell'azienda",
		},
		LeadTitle: {"lead", "lead title", "lead name", "opportunity", "subject", "betreff", "objet", "asunto", "oggetto"},
		LeadScore: {
			"score", "lead score", "punktzahl", "bewertung", "puntuación", "punteggio", "poäng", "pisteet",
			"pistemäärä", "poeng", "punten",
		},
		RelationshipStatus: {"status", "lifecycle stage", "statut", "estado", "stato", "tila"},
		RelationshipTags: {
			"tags", "tag", "labels", "schlagwörter", "schlagworte", "étiquettes", "etiquetas", "etichette", "taggar",
			"etiketter", "tunnisteet", "tagger",
		},
		RelationshipBasis: {
			"contact basis", "legal basis", "kontaktgrundlage", "rechtsgrundlage", "base légale", "base de contacto",
			"base legal", "base giuridica", "rättslig grund", "oikeusperuste", "rettslig grunnlag", "rechtsgrond",
			"retsgrundlag",
		},
	}
)

// synonymIndex is the targets by folded header name, for each kind: the generic names as the kind
// reads them; only the targets keep keeps.
func synonymIndex(kind Kind, keep func(Target) bool) map[string]Target {
	idx := map[string]Target{}
	add := func(t Target, names []string) {
		if !allowed(kind, entityOf(t)) || !keep(t) {
			return
		}
		for _, n := range names {
			if _, taken := idx[fold(n)]; !taken {
				idx[fold(n)] = t
			}
		}
	}
	name, country := PersonName, PersonCountry
	if kind == KindOrganisations {
		name, country = OrganisationName, OrganisationCountry
	}
	for _, t := range Targets {
		add(t, synonyms[t])
	}
	add(name, genericName)
	add(country, genericCountry)
	return idx
}

// SuggestMapping maps each header name it recognises to its target: a name of the synonym table, or a
// custom field's key ("LinkedIn URL" for the key linkedin_url) of a field the kind takes and that can be
// imported. Each target goes to the first column that names it; a column it does not recognise is
// Ignore. It suggests only what import.run takes from the caller: no relationship field without the
// import's line, and no contact basis column for an agent (docs/SPEC.md R-3.9.9, R-3.9.10). It is
// pure: the same header, line, caller and fields give the same mapping.
func SuggestMapping(header []string, kind Kind, line *uuid.UUID, agent bool, defs []customfield.Def) Mapping {
	idx := synonymIndex(kind, func(t Target) bool {
		return (entityOf(t) != "relationship" || line != nil) && (t != RelationshipBasis || !agent)
	})
	for i := range defs {
		d := &defs[i]
		t := CustomTarget(d.EntityType, d.Key)
		if _, _, ok := customOf(t); !ok || d.Archived || !importable(d.Type) || !allowed(kind, string(d.EntityType)) {
			continue
		}
		if _, taken := idx[fold(d.Key)]; !taken {
			idx[fold(d.Key)] = t
		}
	}
	m := make(Mapping, len(header))
	used := map[Target]bool{}
	for i, h := range header {
		if t, ok := idx[fold(h)]; ok && !used[t] {
			m[i], used[t] = t, true
		}
	}
	return m
}
