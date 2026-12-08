package application

import (
	"context"

	"github.com/dujiao-next/internal/constants"
	siteconnectioncontract "github.com/dujiao-next/internal/modules/siteconnection/contract"
	"github.com/dujiao-next/internal/upstream"
)

func (s *Service) supplierAdapter(id uint) (upstream.Adapter, error) {
	conn, err := s.connRepo.GetByID(id)
	if err != nil {
		return nil, err
	}
	if conn == nil {
		return nil, siteconnectioncontract.ErrNotFound
	}
	if conn.Status != constants.ConnectionStatusActive ||
		(conn.Protocol != constants.ConnectionProtocolHongyunV3 && conn.Protocol != constants.ConnectionProtocolHHYY) {
		return nil, siteconnectioncontract.ErrInvalid
	}
	return s.GetAdapter(conn)
}

func (s *Service) LookupSupplierOrder(ctx context.Context, id uint, orderNo string) (*upstream.SupplierOrderStatus, error) {
	adapter, err := s.supplierAdapter(id)
	if err != nil {
		return nil, err
	}
	reader, ok := adapter.(upstream.SupplierOrderLookup)
	if !ok {
		return nil, siteconnectioncontract.ErrInvalid
	}
	return reader.LookupOrder(ctx, orderNo)
}

func (s *Service) CheckSupplierCard(ctx context.Context, id uint, card string) (*upstream.SupplierCardStatus, error) {
	adapter, err := s.supplierAdapter(id)
	if err != nil {
		return nil, err
	}
	reader, ok := adapter.(upstream.SupplierCardChecker)
	if !ok {
		return nil, siteconnectioncontract.ErrInvalid
	}
	return reader.CheckCard(ctx, card)
}
