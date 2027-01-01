package conversation

import (
	"context"
	"errors"
	"slices"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// document is the shape stored in MongoDB, kept separate from Message so that the
// layers above do not depend on the driver.
type document struct {
	ID       bson.ObjectID `bson:"_id"`
	TicketID int64         `bson:"ticketId"`
	// A copy of the ticket's creation time, so the report can pick the tickets of a period
	// with one index. Copying is safe because it never changes.
	TicketCreatedAt time.Time `bson:"ticketCreatedAt,omitempty"`
	Direction       Direction `bson:"direction"`
	Channel         string    `bson:"channel"`
	ExternalID      string    `bson:"externalId,omitempty"`
	ClientMessageID string    `bson:"clientMessageId,omitempty"`
	AuthorName      string    `bson:"authorName"`
	AuthorID        int64     `bson:"authorId,omitempty"`
	Body            string    `bson:"body"`
	CreatedAt       time.Time `bson:"createdAt"`
	Delivery        *delivery `bson:"delivery,omitempty"`
}

type delivery struct {
	Status        DeliveryStatus `bson:"status"`
	Error         DeliveryError  `bson:"error,omitempty"`
	Attempts      int            `bson:"attempts"`
	NextAttemptAt time.Time      `bson:"nextAttemptAt"`
}

type Repo struct {
	messages *mongo.Collection
}

func NewRepo(db *mongo.Database) *Repo {
	return &Repo{messages: db.Collection("messages")}
}

// EnsureIndexes creates the indexes; calling it repeatedly is safe.
func (r *Repo) EnsureIndexes(ctx context.Context) error {
	// Partial index: enforce uniqueness only on documents that have the field, because
	// outbound messages have no externalId and inbound ones have no clientMessageId.
	uniqueWhereExists := func(field string) *options.IndexOptionsBuilder {
		return options.Index().SetUnique(true).
			SetPartialFilterExpression(bson.D{{Key: field, Value: bson.D{{Key: "$exists", Value: true}}}})
	}
	_, err := r.messages.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "ticketId", Value: 1}, {Key: "createdAt", Value: 1}, {Key: "_id", Value: 1}}},
		{Keys: bson.D{{Key: "channel", Value: 1}, {Key: "externalId", Value: 1}}, Options: uniqueWhereExists("externalId")},
		{Keys: bson.D{{Key: "ticketId", Value: 1}, {Key: "clientMessageId", Value: 1}}, Options: uniqueWhereExists("clientMessageId")},
		// The sender polls every second; this index holds only what is waiting to be sent.
		{Keys: bson.D{{Key: "createdAt", Value: 1}, {Key: "_id", Value: 1}}, Options: options.Index().
			SetName("pending_delivery").
			SetPartialFilterExpression(bson.D{{Key: "delivery.status", Value: DeliveryPending}})},
		// Holds every field that FirstResponse reads, so the report never loads message bodies.
		{Keys: bson.D{
			{Key: "ticketCreatedAt", Value: 1}, {Key: "ticketId", Value: 1}, {Key: "direction", Value: 1},
			{Key: "createdAt", Value: 1}, {Key: "channel", Value: 1}, {Key: "delivery.status", Value: 1},
		}, Options: options.Index().SetName("first_response")},
	})
	return err
}

// Insert stores the message and returns it with its ID. A unique key conflict returns
// ErrDuplicate.
func (r *Repo) Insert(ctx context.Context, m Message) (Message, error) {
	doc := document{
		ID:              bson.NewObjectID(),
		TicketID:        m.TicketID,
		TicketCreatedAt: m.TicketCreatedAt,
		Direction:       m.Direction,
		Channel:         m.Channel,
		ExternalID:      m.ExternalID,
		ClientMessageID: m.ClientMessageID,
		AuthorName:      m.AuthorName,
		AuthorID:        m.AuthorID,
		Body:            m.Body,
		CreatedAt:       m.CreatedAt,
	}
	if d := m.Delivery; d != nil {
		doc.Delivery = &delivery{Status: d.Status, Error: d.Error, Attempts: d.Attempts, NextAttemptAt: d.NextAttemptAt}
	}
	_, err := r.messages.InsertOne(ctx, doc)
	if mongo.IsDuplicateKeyError(err) {
		return Message{}, ErrDuplicate
	}
	if err != nil {
		return Message{}, err
	}
	return doc.message(), nil
}

func (r *Repo) FindByExternalID(ctx context.Context, channel, externalID string) (Message, error) {
	return r.findOne(ctx, bson.D{{Key: "channel", Value: channel}, {Key: "externalId", Value: externalID}})
}

func (r *Repo) FindByClientID(ctx context.Context, ticketID int64, clientMessageID string) (Message, error) {
	return r.findOne(ctx, bson.D{{Key: "ticketId", Value: ticketID}, {Key: "clientMessageId", Value: clientMessageID}})
}

func (r *Repo) findOne(ctx context.Context, filter bson.D, opts ...options.Lister[options.FindOneOptions]) (Message, error) {
	var doc document
	err := r.messages.FindOne(ctx, filter, opts...).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Message{}, ErrNotFound
	}
	if err != nil {
		return Message{}, err
	}
	return doc.message(), nil
}

// ListByTicket returns the limit newest messages, ordered oldest first.
func (r *Repo) ListByTicket(ctx context.Context, ticketID int64, limit int) ([]Message, error) {
	return r.ListByTickets(ctx, []int64{ticketID}, limit)
}

// ListByTickets is ListByTicket across several tickets.
func (r *Repo) ListByTickets(ctx context.Context, ticketIDs []int64, limit int) ([]Message, error) {
	// Sort descending so the limit keeps the newest messages, then reverse.
	opts := options.Find().
		SetSort(bson.D{{Key: "createdAt", Value: -1}, {Key: "_id", Value: -1}}).
		SetLimit(int64(limit))
	cur, err := r.messages.Find(ctx, bson.D{{Key: "ticketId", Value: bson.D{{Key: "$in", Value: ticketIDs}}}}, opts)
	if err != nil {
		return nil, err
	}
	var docs []document
	if err := cur.All(ctx, &docs); err != nil {
		return nil, err
	}
	messages := make([]Message, 0, len(docs))
	for _, d := range slices.Backward(docs) {
		messages = append(messages, d.message())
	}
	return messages, nil
}

func (d document) message() Message {
	m := Message{
		ID:              d.ID.Hex(),
		TicketID:        d.TicketID,
		TicketCreatedAt: d.TicketCreatedAt.UTC(),
		Direction:       d.Direction,
		Channel:         d.Channel,
		ExternalID:      d.ExternalID,
		ClientMessageID: d.ClientMessageID,
		AuthorName:      d.AuthorName,
		AuthorID:        d.AuthorID,
		Body:            d.Body,
		CreatedAt:       d.CreatedAt.UTC(),
	}
	if x := d.Delivery; x != nil {
		m.Delivery = &Delivery{Status: x.Status, Error: x.Error, Attempts: x.Attempts, NextAttemptAt: x.NextAttemptAt.UTC()}
	}
	return m
}
