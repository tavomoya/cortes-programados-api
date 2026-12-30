package outage

import "strings"

var provinces = map[string]string{}

func init() {
	for _, name := range []string{
		"Azua", "Bahoruco", "Barahona", "Dajabón", "Distrito Nacional", "Duarte", "El Seibo", "Elías Piña",
		"Espaillat", "Hato Mayor", "Hermanas Mirabal", "Independencia", "La Altagracia", "La Romana", "La Vega",
		"María Trinidad Sánchez", "Monseñor Nouel", "Monte Cristi", "Monte Plata", "Pedernales", "Peravia",
		"Puerto Plata", "Samaná", "San Cristóbal", "San José de Ocoa", "San Juan", "San Pedro de Macorís",
		"Sánchez Ramírez", "Santiago", "Santiago Rodríguez", "Santo Domingo", "Valverde",
	} {
		provinces[key(name)] = name
	}
	for alias, name := range map[string]string{
		"El Seybo": "El Seibo", "Baoruco": "Bahoruco", "Montecristi": "Monte Cristi",
		"San Juan de la Maguana": "San Juan", "Salcedo": "Hermanas Mirabal", "Valverde Mao": "Valverde",
		"Hato Mayor del Rey": "Hato Mayor",
	} {
		provinces[key(alias)] = name
	}
}

// key also drops spaces, because PDF extraction can lose or add them.
func key(s string) string { return strings.ReplaceAll(Fold(s), " ", "") }

// Province returns the official spelling of a province name, whatever its
// accents, case or spacing, and whether the name is a province at all.
func Province(s string) (string, bool) {
	name, ok := provinces[key(s)]
	return name, ok
}

// ProvinceEnding finds the only province whose name ends in s, for text that
// lost its first letters.
func ProvinceEnding(s string) (string, bool) {
	k, match := key(s), ""
	if len(k) < 5 {
		return "", false
	}
	for full, name := range provinces {
		if strings.HasSuffix(full, k) && name != match {
			if match != "" {
				return "", false
			}
			match = name
		}
	}
	return match, match != ""
}
