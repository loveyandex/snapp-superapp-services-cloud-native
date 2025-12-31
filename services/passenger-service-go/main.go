package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/gin-gonic/gin"
	_ "github.com/lib/pq"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
)

var (
	db                *sql.DB
	kafkaWriter       *kafka.Writer
	rideRequestsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "ride_requests_total",
			Help: "Total number of ride requests",
		},
		[]string{"status"},
	)
	rideDuration = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "ride_duration_seconds",
			Help:    "Ride duration in seconds",
			Buckets: prometheus.DefBuckets,
		},
		[]string{"status"},
	)
)

func init() {
	prometheus.MustRegister(rideRequestsTotal)
	prometheus.MustRegister(rideDuration)
}

type Ride struct {
	ID          int64     `json:"id"`
	UserID      int64     `json:"user_id"`
	PickupLat   float64   `json:"pickup_lat"`
	PickupLng   float64   `json:"pickup_lng"`
	DropoffLat  float64   `json:"dropoff_lat"`
	DropoffLng  float64   `json:"dropoff_lng"`
	Status      string    `json:"status"`
	DriverID    *int64    `json:"driver_id,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type RideRequest struct {
	UserID     int64   `json:"user_id" binding:"required"`
	PickupLat  float64 `json:"pickup_lat" binding:"required"`
	PickupLng  float64 `json:"pickup_lng" binding:"required"`
	DropoffLat float64 `json:"dropoff_lat" binding:"required"`
	DropoffLng float64 `json:"dropoff_lng" binding:"required"`
}

func main() {
	var err error
	
	// Database connection
	dbHost := getEnv("DB_HOST", "localhost")
	dbPort := getEnv("DB_PORT", "5432")
	dbUser := getEnv("DB_USER", "postgres")
	dbPassword := getEnv("DB_PASSWORD", "postgres")
	dbName := getEnv("DB_NAME", "snapp_passenger")
	
	dsn := fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=disable",
		dbHost, dbPort, dbUser, dbPassword, dbName)
	
	db, err = sql.Open("postgres", dsn)
	if err != nil {
		log.Fatal("Failed to connect to database:", err)
	}
	defer db.Close()
	
	if err = db.Ping(); err != nil {
		log.Fatal("Failed to ping database:", err)
	}
	
	// Initialize database schema
	initDB()
	
	// Kafka writer
	kafkaBrokers := getEnv("KAFKA_BOOTSTRAP_SERVERS", "localhost:9092")
	kafkaWriter = &kafka.Writer{
		Addr:     kafka.TCP(kafkaBrokers),
		Topic:    "ride_events",
		Balancer: &kafka.LeastBytes{},
	}
	defer kafkaWriter.Close()
	
	// Router
	router := gin.Default()
	
	// Routes
	router.GET("/health", healthCheck)
	router.GET("/metrics", gin.WrapH(promhttp.Handler()))
	router.POST("/passenger/rides", requestRide)
	router.GET("/passenger/rides/:id", getRide)
	router.GET("/passenger/rides/user/:userId", getUserRides)
	
	port := getEnv("PORT", "8080")
	log.Printf("Passenger service starting on port %s", port)
	log.Fatal(http.ListenAndServe(":"+port, router))
}

func initDB() {
	query := `
	CREATE TABLE IF NOT EXISTS rides (
		id SERIAL PRIMARY KEY,
		user_id BIGINT NOT NULL,
		pickup_lat DOUBLE PRECISION NOT NULL,
		pickup_lng DOUBLE PRECISION NOT NULL,
		dropoff_lat DOUBLE PRECISION NOT NULL,
		dropoff_lng DOUBLE PRECISION NOT NULL,
		status VARCHAR(50) NOT NULL DEFAULT 'pending',
		driver_id BIGINT,
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
		updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_rides_user_id ON rides(user_id);
	CREATE INDEX IF NOT EXISTS idx_rides_status ON rides(status);
	`
	
	_, err := db.Exec(query)
	if err != nil {
		log.Fatal("Failed to initialize database:", err)
	}
}

func healthCheck(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "OK"})
}

func requestRide(c *gin.Context) {
	var req RideRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	
	ctx := c.Request.Context()
	tracer := otel.Tracer("passenger-service")
	ctx, span := tracer.Start(ctx, "requestRide")
	defer span.End()
	
	// Insert ride
	query := `INSERT INTO rides (user_id, pickup_lat, pickup_lng, dropoff_lat, dropoff_lng, status)
	          VALUES ($1, $2, $3, $4, $5, 'pending') RETURNING id, created_at, updated_at`
	
	var ride Ride
	err := db.QueryRowContext(ctx, query, req.UserID, req.PickupLat, req.PickupLng, req.DropoffLat, req.DropoffLng).
		Scan(&ride.ID, &ride.CreatedAt, &ride.UpdatedAt)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create ride"})
		return
	}
	
	ride.UserID = req.UserID
	ride.PickupLat = req.PickupLat
	ride.PickupLng = req.PickupLng
	ride.DropoffLat = req.DropoffLat
	ride.DropoffLng = req.DropoffLng
	ride.Status = "pending"
	
	// Publish event
	event := map[string]interface{}{
		"ride_id":    ride.ID,
		"user_id":    ride.UserID,
		"pickup_lat": ride.PickupLat,
		"pickup_lng": ride.PickupLng,
		"dropoff_lat": ride.DropoffLat,
		"dropoff_lng": ride.DropoffLng,
		"status":     ride.Status,
		"timestamp":  time.Now().Unix(),
	}
	
	eventJSON, _ := json.Marshal(event)
	kafkaWriter.WriteMessages(ctx, kafka.Message{
		Key:   []byte(fmt.Sprintf("ride-%d", ride.ID)),
		Value: eventJSON,
	})
	
	rideRequestsTotal.WithLabelValues("pending").Inc()
	
	c.JSON(http.StatusCreated, ride)
}

func getRide(c *gin.Context) {
	id := c.Param("id")
	
	query := `SELECT id, user_id, pickup_lat, pickup_lng, dropoff_lat, dropoff_lng, 
	          status, driver_id, created_at, updated_at FROM rides WHERE id = $1`
	
	var ride Ride
	err := db.QueryRow(query, id).Scan(
		&ride.ID, &ride.UserID, &ride.PickupLat, &ride.PickupLng,
		&ride.DropoffLat, &ride.DropoffLng, &ride.Status, &ride.DriverID,
		&ride.CreatedAt, &ride.UpdatedAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "Ride not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get ride"})
		return
	}
	
	c.JSON(http.StatusOK, ride)
}

func getUserRides(c *gin.Context) {
	userID := c.Param("userId")
	
	query := `SELECT id, user_id, pickup_lat, pickup_lng, dropoff_lat, dropoff_lng, 
	          status, driver_id, created_at, updated_at FROM rides WHERE user_id = $1 
	          ORDER BY created_at DESC LIMIT 50`
	
	rows, err := db.Query(query, userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get rides"})
		return
	}
	defer rows.Close()
	
	var rides []Ride
	for rows.Next() {
		var ride Ride
		err := rows.Scan(
			&ride.ID, &ride.UserID, &ride.PickupLat, &ride.PickupLng,
			&ride.DropoffLat, &ride.DropoffLng, &ride.Status, &ride.DriverID,
			&ride.CreatedAt, &ride.UpdatedAt,
		)
		if err != nil {
			continue
		}
		rides = append(rides, ride)
	}
	
	c.JSON(http.StatusOK, rides)
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

