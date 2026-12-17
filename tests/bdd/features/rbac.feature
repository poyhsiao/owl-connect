# language: zh-TW

Feature: RBAC 角色與權限
  作為 Workspace Owner
  我要以具名 Permission 指派角色給成員
  以便授權最小化且可自訂，不依賴使用者身分硬編碼

  參照：ADR-0007（驗收 2）、GLOSSARY.md（Permission / Role / Membership）

  Background:
    Given Workspace「甲」已建立，Owner 為「甲 Owner」
    And Permission 清單包含 connections.create、members.invite、roles.assign
    And 乙使用者是甲的 Member（Viewer 範本角色）

  Scenario: 預設角色範本可授權
    When 甲 Owner 把乙使用者指派為 Admin 範本角色
    Then 乙使用者取得範本角色附帶的全部 Permission
    And 乙可執行範本定義的操作（如建立 Connection）

  Scenario: 自訂角色僅含被指派的 Permission
    Given 甲 Owner 建立自訂角色「唯讀維運」
    And 該角色僅指派 runs.read 與 connections.read
    When 乙使用者被指派此角色
    Then 乙可讀取甲的 Runs
    And 乙建立 Connection 時被拒絕

  Scenario: Permission 判斷優先於角色名稱
    Given 自訂角色「唯讀維運」僅含 runs.read
    When 乙使用者（指派此角色）請求建立 Connection
    Then 系統回傳 403
    And 授權依據為 Permission，不依角色名稱硬編碼判斷
