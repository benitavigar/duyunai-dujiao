package contract

import trafficdomain "github.com/dujiao-next/internal/modules/traffic/domain"

type Store interface {
	CreatePageView(pageView *trafficdomain.PageView) error
}
