package commerce

import (
	"math"
	"strings"

	"github.com/kirankumar-varri/twiggy/internal/domain"
)

const (
	ETABasisAddressCoords = "address_coords"
	ETABasisCityFallback  = "city_fallback"
)

type coords struct {
	lat float64
	lng float64
}

// cityCentroids are computed averages from data/twiggy_genie_v1/restaurants.json.
var cityCentroids = map[string]coords{
	"bengaluru": {lat: 12.9680, lng: 77.5871},
	"mumbai":    {lat: 19.0590, lng: 72.8782},
	"delhi":     {lat: 28.6225, lng: 77.2146},
	"hyderabad": {lat: 17.3892, lng: 78.4804},
	"pune":      {lat: 18.5116, lng: 73.8745},
	"chennai":   {lat: 13.0689, lng: 80.2747},
}

// HaversineKM returns the great-circle distance in kilometers between two coordinates.
func HaversineKM(lat1, lng1, lat2, lng2 float64) float64 {
	const earthRadiusKM = 6371.0
	dLat := (lat2 - lat1) * math.Pi / 180.0
	dLng := (lng2 - lng1) * math.Pi / 180.0
	rLat1 := lat1 * math.Pi / 180.0
	rLat2 := lat2 * math.Pi / 180.0
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(rLat1)*math.Cos(rLat2)*math.Sin(dLng/2)*math.Sin(dLng/2)
	c := 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
	return earthRadiusKM * c
}

// ComputeETA computes prep_minutes + round(haversine_km * 4 + 5) capped cleanly at 180 minutes.
func ComputeETA(prepMinutes int, restLat, restLng float64, city string, addr *domain.Address) (int, string) {
	if prepMinutes <= 0 {
		prepMinutes = 15
	}
	basis := ETABasisCityFallback
	targetLat, targetLng := restLat, restLng

	if addr != nil && addr.Lat != nil && addr.Lng != nil {
		targetLat = *addr.Lat
		targetLng = *addr.Lng
		basis = ETABasisAddressCoords
	} else if c, ok := cityCentroids[strings.ToLower(strings.TrimSpace(city))]; ok {
		targetLat = c.lat
		targetLng = c.lng
	}

	distKM := HaversineKM(restLat, restLng, targetLat, targetLng)
	travel := int(math.Round(distKM*4.0 + 5.0))
	if travel < 5 {
		travel = 5
	}
	eta := prepMinutes + travel
	if eta > 180 {
		eta = 180
	}
	return eta, basis
}
