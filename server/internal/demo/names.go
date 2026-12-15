package demo

// The demo's fictional content. Every name is made up from common given names and surnames and
// generic company words; every address and web domain is under .example, which is reserved for
// documentation (RFC 2606, RFC 6761) and never reaches anyone. Phone numbers are from the ranges set
// aside for drama (Ofcom's 020 7946 0xxx; 555-01xx in North America).

// country is where demo organisations and people are: its cities, the legal form its companies' names
// end in, and the names its people are given.
type country struct {
	code   string
	cities []string
	legal  string
	names  nameSet
}

// nameSet is a language's given names and surnames.
type nameSet struct {
	given, family []string
}

var (
	germanNames = nameSet{
		given:  []string{"Anna", "Lukas", "Sophie", "Jonas", "Lena", "Felix", "Marie", "Paul", "Clara", "Moritz"},
		family: []string{"Becker", "Hofmann", "Keller", "Brunner", "Weber", "Huber", "Fischer", "Graf", "Wagner", "Steiner"},
	}
	englishNames = nameSet{
		given:  []string{"Oliver", "Emma", "Jack", "Grace", "Henry", "Chloe", "Samuel", "Megan", "Daniel", "Ruth"},
		family: []string{"Turner", "Hughes", "Bennett", "Collins", "Murphy", "Walsh", "Carter", "Morgan", "Price", "Doyle"},
	}
	frenchNames = nameSet{
		given:  []string{"Camille", "Hugo", "Chloé", "Louis", "Manon", "Théo", "Inès", "Julien"},
		family: []string{"Moreau", "Laurent", "Girard", "Fournier", "Lambert", "Fontaine", "Mercier", "Rousseau"},
	}
	dutchNames = nameSet{
		given:  []string{"Daan", "Sanne", "Bram", "Fleur", "Ruben", "Noor", "Jesse", "Lotte"},
		family: []string{"de Vries", "Bakker", "Visser", "Smit", "Meijer", "de Boer", "Mulder", "Bos"},
	}
	swedishNames = nameSet{
		given:  []string{"Erik", "Elsa", "Oskar", "Maja", "Axel", "Ebba", "Nils", "Astrid"},
		family: []string{"Lindqvist", "Berg", "Nyström", "Holm", "Ekström", "Sjöberg", "Forsberg", "Wallin"},
	}
	danishNames = nameSet{
		given:  []string{"Mads", "Freja", "Rasmus", "Ida", "Magnus", "Signe", "Emil", "Karen"},
		family: []string{"Jensen", "Nielsen", "Madsen", "Kristensen", "Dahl", "Lund", "Thomsen", "Vestergaard"},
	}
	finnishNames = nameSet{
		given:  []string{"Aino", "Eero", "Helmi", "Onni", "Venla", "Leevi", "Kaisa", "Mikko"},
		family: []string{"Virtanen", "Korhonen", "Mäkinen", "Nieminen", "Lehtonen", "Laine", "Heikkinen", "Salo"},
	}
	spanishNames = nameSet{
		given:  []string{"Lucía", "Pablo", "Carmen", "Javier", "Elena", "Diego", "Marta", "Andrés"},
		family: []string{"García", "Martín", "Ruiz", "Navarro", "Torres", "Romero", "Ortega", "Serrano"},
	}
	italianNames = nameSet{
		given:  []string{"Giulia", "Marco", "Chiara", "Luca", "Sara", "Matteo", "Elisa", "Davide"},
		family: []string{"Rossi", "Bianchi", "Romano", "Colombo", "Ricci", "Greco", "Marino", "Conti"},
	}
)

// countries are the demo's thirteen countries, including DE, AT and CH, so the outreach rules have
// cases (docs/SPEC.md §3.14).
var countries = []country{
	{"DE", []string{"Berlin", "Hamburg", "Munich", "Cologne", "Leipzig"}, "GmbH", germanNames},
	{"AT", []string{"Vienna", "Graz", "Linz", "Salzburg"}, "GmbH", germanNames},
	{"CH", []string{"Zurich", "Basel", "Bern", "Lausanne"}, "AG", germanNames},
	{"GB", []string{"London", "Manchester", "Bristol", "Leeds", "Edinburgh"}, "Ltd", englishNames},
	{"US", []string{"Austin", "Denver", "Boston", "Seattle", "Chicago"}, "Inc.", englishNames},
	{"IE", []string{"Dublin", "Cork", "Galway"}, "Ltd", englishNames},
	{"FR", []string{"Paris", "Lyon", "Nantes", "Lille"}, "SAS", frenchNames},
	{"NL", []string{"Amsterdam", "Rotterdam", "Utrecht", "Eindhoven"}, "B.V.", dutchNames},
	{"SE", []string{"Stockholm", "Gothenburg", "Malmö"}, "AB", swedishNames},
	{"DK", []string{"Copenhagen", "Aarhus", "Odense"}, "ApS", danishNames},
	{"FI", []string{"Helsinki", "Tampere", "Espoo"}, "Oy", finnishNames},
	{"ES", []string{"Madrid", "Barcelona", "Valencia"}, "S.L.", spanishNames},
	{"IT", []string{"Milan", "Turin", "Bologna", "Rome"}, "S.r.l.", italianNames},
}

// Words of organisation names: a made-up first word and a generic second one.
var (
	orgWords = []string{
		"Alder", "Birchwood", "Cedarline", "Harbourlight", "Lumen", "Quill", "Meridian", "Kestrel", "Juniper",
		"Orchard", "Saffron", "Tamarind", "Vireo", "Wrenfield", "Brightwater", "Copperleaf", "Driftwood",
		"Fernhill", "Granite", "Halcyon", "Ironbark", "Larkspur", "Mossgrove", "Oakridge", "Pinecrest",
		"Redwing", "Silverline", "Thistle", "Willowmere", "Bluefin", "Coral", "Elmstead", "Foxglove",
		"Glimmer", "Hazel", "Indigo", "Kite", "Lindenhof", "Marlow", "Northgate", "Ostara", "Pebble",
	}
	orgKinds = []string{
		"Analytics", "Logistics", "Health", "Foods", "Labs", "Systems", "Robotics", "Energy", "Media",
		"Retail", "Engineering", "Capital", "Studios", "Mobility", "Materials",
	}
	industries = []string{
		"Logistics", "Healthcare", "Retail", "Manufacturing", "Financial services", "Energy", "Media",
		"Education", "Hospitality", "Software",
	}
	sizes  = []string{"1-10", "11-50", "51-200", "201-500", "501-1000", "1001-5000", "5001+"}
	titles = []string{
		"CTO", "Head of Operations", "Procurement Manager", "CFO", "VP Engineering", "Product Lead",
		"Managing Director", "IT Manager", "Partner Manager", "Head of Data", "COO", "Marketing Director",
	}
	tags = []string{"enterprise", "smb", "priority", "renewal", "event-lead", "newsletter"}
)

// Deal content per line.
var (
	consultingWork = []string{
		"Data strategy review", "ERP rollout", "Cloud migration", "Security audit", "Process redesign",
		"Team training programme", "Analytics platform build", "Supply chain assessment",
	}
	saasPlans        = []string{"Team", "Business", "Enterprise"}
	saasSeatPrices   = []int64{2500, 4500, 8000} // per seat and month, in cents, by plan
	partnershipKinds = []string{"Reseller agreement", "Co-marketing partnership", "Referral partnership", "Integration partnership"}
	lostComments     = []string{
		"Went with a cheaper local provider.", "Budget frozen until next financial year.",
		"Decided to build it in house.", "No reply after three follow-ups.", "",
	}
	regions = []string{"DACH", "Nordics", "Benelux", "UK and Ireland", "Southern Europe", "North America"}
	sources = []string{"Conference", "Former colleague", "Website", "Partner referral", "Webinar"}
)

// Activity subjects by type; %s is the contact's given name.
var (
	doneSubjects = map[string][]string{
		"call":    {"Intro call with %s", "Check-in call with %s", "Call with %s about the budget"},
		"meeting": {"Discovery meeting with %s", "Workshop with %s's team"},
		"email":   {"Sent the case studies to %s", "Answered %s's questions on security"},
	}
	nextSubjects = map[string][]string{
		"call":     {"Follow-up call with %s", "Call %s about the proposal"},
		"meeting":  {"Proposal walkthrough with %s", "Demo for %s's team"},
		"email":    {"Send the revised proposal to %s", "Send %s the reference list"},
		"task":     {"Prepare pricing options for %s", "Draft the statement of work for %s"},
		"deadline": {"Proposal due to %s"},
	}
	activityTypes = []string{"call", "meeting", "email", "task", "deadline"}
)

// Notes; %[1]s is the contact's given name, %[2]s the organisation.
var notes = []string{
	"**Discovery call** with %[1]s.\n\n- %[2]s wants results before the end of the quarter\n- Budget owner is the CFO\n- Next: send two options with prices",
	"%[1]s asked for references from their industry. Sent three; they liked the second one most.",
	"Met %[1]s at the conference. %[2]s is replacing its current tool next year.",
	"Pricing feedback from %[1]s: the annual option works, monthly is too expensive for them.",
	"%[2]s's legal team needs our data processing agreement before signing.",
	"Internal: keep %[1]s in the loop on every change; they are the champion here.",
	"%[1]s is out until the end of the month; follow up with their deputy meanwhile.",
	"Security questionnaire from %[2]s answered and returned.",
}
