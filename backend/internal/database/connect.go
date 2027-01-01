package database

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// Connect opens both databases, which api, worker and migrate all need.
// close must be called when you are done with them.
func Connect(ctx context.Context, postgresURL, mongoURI, mongoDatabase string) (pool *pgxpool.Pool, db *mongo.Database, close func(), err error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	pool, err = ConnectPostgres(ctx, postgresURL)
	if err != nil {
		return nil, nil, nil, err
	}
	client, err := ConnectMongo(ctx, mongoURI)
	if err != nil {
		pool.Close()
		return nil, nil, nil, err
	}
	close = func() {
		pool.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := client.Disconnect(ctx); err != nil {
			slog.Warn("disconnect mongo", "error", err)
		}
	}
	return pool, client.Database(mongoDatabase), close, nil
}
