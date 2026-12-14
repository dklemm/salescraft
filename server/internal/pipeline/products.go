package pipeline

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// CreateProductInput is the input of product.create.
type CreateProductInput struct {
	BusinessLineID uuid.UUID `json:"businessLineId"`
	Name           string    `json:"name" minLength:"1" maxLength:"100" doc:"Unique among the line's products in use, whatever its case; surrounding spaces are dropped."`
}

// BusinessLines is the line the product is created in.
func (in CreateProductInput) BusinessLines() []uuid.UUID { return []uuid.UUID{in.BusinessLineID} }

// Validate refuses a blank or overlong name.
func (in CreateProductInput) Validate() error { return checkName("the name", in.Name) }

// CreateProduct adds a product to a business line that is not archived.
var CreateProduct = command.Define(command.Info{
	Name: "product.create", Permission: command.PermSettings,
	Summary: "Create a product in a business line",
}, createProduct)

func createProduct(ctx context.Context, tx command.Tx, actor *command.Actor, in CreateProductInput) (Product, []command.EntityRef, error) {
	if _, err := LockLine(ctx, tx, actor, in.BusinessLineID); err != nil {
		return Product{}, nil, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Product{}, nil, fmt.Errorf("product id: %w", err)
	}
	p, err := tx.Q.CreateProduct(ctx, db.CreateProductParams{
		WorkspaceID: actor.Workspace, ID: id, BusinessLineID: in.BusinessLineID, Name: strings.TrimSpace(in.Name),
	})
	if store.UniqueViolation(err, "products_name") {
		return Product{}, nil, ErrProductNameTaken
	}
	if err != nil {
		return Product{}, nil, fmt.Errorf("create the product: %w", err)
	}
	return productFrom(&p), []command.EntityRef{command.InLine("product", p.ID, p.BusinessLineID)}, nil
}

// UpdateProductInput is the input of product.update.
type UpdateProductInput struct {
	ProductID uuid.UUID `json:"productId"`
	Name      string    `json:"name" minLength:"1" maxLength:"100" doc:"Unique among the line's products in use, whatever its case; surrounding spaces are dropped."`
}

// Validate refuses a blank or overlong name.
func (in UpdateProductInput) Validate() error { return checkName("the name", in.Name) }

// UpdatedProduct is the answer of product.update and product.archive: the product and what changed.
type UpdatedProduct struct {
	Product
	Changes []command.Change `json:"changes" nullable:"false"`
}

// UpdateProduct renames a product (If-Match: the product's version).
var UpdateProduct = command.Define(command.Info{
	Name: "product.update", Permission: command.PermSettings,
	Summary: "Rename a product",
}, updateProduct)

func updateProduct(ctx context.Context, tx command.Tx, actor *command.Actor, in UpdateProductInput) (UpdatedProduct, []command.EntityRef, error) {
	p, err := lockProduct(ctx, tx, actor, in.ProductID)
	if err != nil {
		return UpdatedProduct{}, nil, err
	}
	if p.ArchivedAt != nil {
		return UpdatedProduct{}, nil, ErrProductArchived
	}
	name := strings.TrimSpace(in.Name)
	changes := command.AddChange(nil, "name", p.Name, name)
	if len(changes) > 0 {
		p, err = tx.Q.RenameProduct(ctx, db.RenameProductParams{WorkspaceID: actor.Workspace, ID: p.ID, Name: name})
		if store.UniqueViolation(err, "products_name") {
			return UpdatedProduct{}, nil, ErrProductNameTaken
		}
		if err != nil {
			return UpdatedProduct{}, nil, fmt.Errorf("rename the product: %w", err)
		}
	}
	return updatedProduct(&p, changes)
}

// ArchiveProductInput is the input of product.archive.
type ArchiveProductInput struct {
	ProductID uuid.UUID `json:"productId"`
}

// ArchiveProduct archives a product: it stays for the records that name it, and is no longer offered.
// Archiving an archived product changes nothing.
var ArchiveProduct = command.Define(command.Info{
	Name: "product.archive", Permission: command.PermSettings,
	Summary: "Archive a product",
}, archiveProduct)

func archiveProduct(ctx context.Context, tx command.Tx, actor *command.Actor, in ArchiveProductInput) (UpdatedProduct, []command.EntityRef, error) {
	p, err := lockProduct(ctx, tx, actor, in.ProductID)
	if err != nil {
		return UpdatedProduct{}, nil, err
	}
	if p.ArchivedAt != nil {
		return updatedProduct(&p, nil)
	}
	p, err = tx.Q.ArchiveProduct(ctx, db.ArchiveProductParams{WorkspaceID: actor.Workspace, ID: p.ID})
	if err != nil {
		return UpdatedProduct{}, nil, fmt.Errorf("archive the product: %w", err)
	}
	return updatedProduct(&p, []command.Change{{Field: "archivedAt", From: nil, To: p.ArchivedAt}})
}

func updatedProduct(p *db.Product, changes []command.Change) (UpdatedProduct, []command.EntityRef, error) {
	if changes == nil {
		changes = []command.Change{}
	}
	return UpdatedProduct{Product: productFrom(p), Changes: changes}, []command.EntityRef{command.InLine("product", p.ID, p.BusinessLineID)}, nil
}

// lockProduct locks a product the actor may see, at the version the caller read, for a command that
// changes it. A product of an archived line is refused, as lockPipelineAnyVersion refuses a pipeline.
func lockProduct(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) (db.Product, error) {
	p, err := tx.Q.LockProduct(ctx, db.LockProductParams{WorkspaceID: actor.Workspace, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Product{}, ErrProductNotFound
	}
	if err != nil {
		return db.Product{}, fmt.Errorf("read the product: %w", err)
	}
	if err := visible(actor, p.BusinessLineID, ErrProductNotFound); err != nil {
		return db.Product{}, err
	}
	if err := lineInUse(ctx, tx, actor, p.BusinessLineID); err != nil {
		return db.Product{}, err
	}
	if err := tx.CheckExpectedVersion(p.Version); err != nil {
		return db.Product{}, fmt.Errorf("product %s: %w", id, err)
	}
	return p, nil
}

// lineInUse locks the line of a record a command changes, and refuses the command while the line is
// archived (ErrBusinessLineArchived). The record is locked first: no command locks a line and then a
// record of it, so the order cannot deadlock.
func lineInUse(ctx context.Context, tx command.Tx, actor *command.Actor, line uuid.UUID) error {
	if _, err := LockLine(ctx, tx, actor, line); err != nil {
		return fmt.Errorf("business line %s: %w", line, err)
	}
	return nil
}

// LockLine locks a business line the actor may see and that is not archived, for a command that adds
// to it.
func LockLine(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) (db.BusinessLine, error) {
	l, err := LockVisibleLine(ctx, tx, actor, id)
	if err == nil && l.ArchivedAt != nil {
		return db.BusinessLine{}, ErrBusinessLineArchived
	}
	return l, err
}

// LockVisibleLine locks a business line the actor may see, archived or not; a line hidden from the
// actor is not found (docs/SPEC.md R-2.6).
func LockVisibleLine(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) (db.BusinessLine, error) {
	l, err := tx.Q.LockBusinessLine(ctx, db.LockBusinessLineParams{WorkspaceID: actor.Workspace, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.BusinessLine{}, ErrBusinessLineNotFound
	}
	if err != nil {
		return db.BusinessLine{}, fmt.Errorf("read the business line: %w", err)
	}
	if err := visible(actor, l.ID, ErrBusinessLineNotFound); err != nil {
		return db.BusinessLine{}, err
	}
	return l, nil
}
