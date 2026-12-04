package service

import (
	"context"
	"errors"

	"hivemtk-user/internal/model"
	_type "hivemtk-user/internal/pkg/utils/type"
	"hivemtk-user/internal/repository"
)

type OrderService struct {
	repo repository.OrderRepository
}

func NewOrderService() *OrderService {
	return &OrderService{repo: repository.NewOrderRepository()}
}

func (s *OrderService) CreateOrder(ctx context.Context, order model.Order) (*model.Order, error) {
	if err := s.repo.Create(ctx, &order); err != nil {
		return nil, err
	}
	return &order, nil
}

func (s *OrderService) CreateOrderFromRequest(ctx context.Context, order *model.Order) (*model.Order, error) {
	if order == nil {
		return nil, errors.New("订单不能为空")
	}
	if order.Status == 0 {
		order.Status = _type.OrderStatusPending
	}
	if err := s.repo.Create(ctx, order); err != nil {
		return nil, err
	}
	return order, nil
}

func (s *OrderService) GetOrderByID(ctx context.Context, id string) (*model.Order, error) {
	return s.repo.GetByStringID(ctx, id)
}

func (s *OrderService) GetOrderList(ctx context.Context, page int, limit int) ([]*model.Order, int64, error) {
	return s.repo.GetOrderList(ctx, page, limit)
}

func (s *OrderService) CancelOrder(ctx context.Context, id string, reason string) error {
	order, err := s.repo.GetByStringID(ctx, id)
	if err != nil {
		return err
	}
	if order.Status == _type.OrderStatusSuccess {
		return errors.New("已支付订单不可取消")
	}
	if order.Status == _type.OrderStatusForceClose {
		return errors.New("订单已关闭,无需取消")
	}
	return s.repo.UpdateOrderStatusById(ctx, id, _type.OrderStatusForceClose)
}

func (s *OrderService) DeleteOrder(ctx context.Context, id string) error {
	return s.repo.Delete(ctx, id)
}

func (s *OrderService) GetRecentOrderList(ctx context.Context) ([]*model.Order, error) {
	return s.repo.GetRecentOrderList(ctx)
}

func (s *OrderService) UpdateOrderStatusById(ctx context.Context, id string, status _type.OrderStatusType) error {
	return s.repo.UpdateOrderStatusById(ctx, id, status)
}

func (s *OrderService) UpdateOrder(ctx context.Context, order *model.Order) error {
	return s.repo.Update(ctx, order)
}
