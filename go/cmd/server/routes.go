package main

import (
	"github.com/gin-gonic/gin"
	"github.com/wilddog64/shopping-cart-order/internal/checkout"
	"github.com/wilddog64/shopping-cart-order/internal/order"
)

func registerOrderRoutes(router *gin.Engine, orders *order.Handler, checkouts *checkout.Handler, middleware ...gin.HandlerFunc) {
	api := router.Group("/api/orders", middleware...)
	api.POST("/checkout", checkouts.Checkout)
	api.GET("", orders.ListOrdersByCustomer)
	api.GET("/:orderId", orders.GetOrder)
	api.POST("/:orderId/cancel", orders.CancelOrder)
}
