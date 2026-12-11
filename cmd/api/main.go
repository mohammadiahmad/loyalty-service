package main

import (
	"context"
	"embed"
	"log"
	"os"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/mohammadiahmad/loyalty-service/internal/db"
	converttocoupon "github.com/mohammadiahmad/loyalty-service/internal/points/convert_to_coupon"
	mockrideevent "github.com/mohammadiahmad/loyalty-service/internal/points/mock_ride_event"
	readbalance "github.com/mohammadiahmad/loyalty-service/internal/points/read_balance"
)

//go:embed web/index.html
var devPage embed.FS

func main() {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		log.Fatal("DATABASE_URL must be set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	pool, err := db.Open(ctx, databaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()

	app := fiber.New()
	api := app.Group("/api/v1")
	readbalance.RegisterRoutes(api, pool)
	converttocoupon.RegisterRoutes(api.Group("/coupons"), pool)
	if os.Getenv("APP_ENV") == "development" {
		app.Get("/", func(c fiber.Ctx) error {
			page, err := devPage.ReadFile("web/index.html")
			if err != nil {
				return fiber.NewError(fiber.StatusInternalServerError, "could not load development console")
			}
			c.Set("Content-Type", "text/html; charset=utf-8")
			return c.Send(page)
		})
		mockrideevent.RegisterRoutes(api.Group("/dev"), pool)
	}

	address := os.Getenv("HTTP_ADDR")
	if address == "" {
		address = "127.0.0.1:8080"
	}
	log.Fatal(app.Listen(address))
}
