@LOG-6384 @release-6.6
Feature: Discarded Logs Alert
  As a user of ClusterLogForwarder
  I want to be alerted when logs are discarded at the source
  So that I can investigate and take action

  Background:
    Given a running OpenShift cluster
    And the cluster-logging-operator is deployed
    And Prometheus monitoring is available
    And an Http Receiver is deployed

  @alert
  Scenario: Alert is generated when logs are discarded from a specific namespace
    Given a ClusterLogForwarder with input tuning MaxMessageSize set to 1024
    When an application continuously logs lines exceeding 10240 bytes
    And I create the ClusterLogForwarder
    Then the CollectorSourceDiscardedLogs alert should be triggered within 10 minutes
    And the CollectorSourceDiscardedLogs alert should include component labels "namespace,component_id,app_kubernetes_io_instance"

  @default-config
  Scenario: Alerts are silent with default configuration and sane logs
    Given a ClusterLogForwarder
    When an application continuously logs lines exceeding 1024 bytes
    And I create the ClusterLogForwarder
    Then the CollectorSourceDiscardedLogs alert should not be triggered within 10 minutes
