package com.snapp.superapp.payment.dto;

import jakarta.validation.constraints.NotNull;

public class RefundRequest {
    @NotNull
    private Long paymentId;
    
    private String reason;
    
    // Getters and Setters
    public Long getPaymentId() { return paymentId; }
    public void setPaymentId(Long paymentId) { this.paymentId = paymentId; }
    
    public String getReason() { return reason; }
    public void setReason(String reason) { this.reason = reason; }
}

