port module Workspace exposing (main)

import Abakuc.Grid as Grid exposing (Filter, Grid, emptyFilter)
import Browser
import Dict exposing (Dict)
import Html exposing (..)
import Html.Attributes exposing (..)
import Html.Events exposing (onClick)



-- Values crossing these ports are presentation data only. The server validates
-- every action against its own ledger, session, seal and approval generation.


type alias Snapshot =
    { grids : List Grid
    , today : String
    , week : String
    , month : String
    , start : String
    , role : String
    , label : String
    , balance : String
    , observation : String
    , stamp : String
    , used : String
    , waiting : Int
    , settled : Int
    , notice : Int
    , admin : Bool
    , enabled : Bool
    , maker : Bool
    , connected : Bool
    , ready : Bool
    , trial : String
    , standalone : Bool
    }


port receive : (Snapshot -> msg) -> Sub msg


port command : ( String, String ) -> Cmd msg


type alias Model =
    { snapshot : Snapshot, page : String, filters : Dict String Filter, collapsed : Bool }


type Msg
    = Select String
    | Invoke String String
    | Change String (Filter -> Filter)
    | Refresh Snapshot
    | Toggle


main =
    Browser.element
        { init = \s -> ( Model s s.start Dict.empty False, Cmd.none )
        , update = update
        , view = view
        , subscriptions = always (receive Refresh)
        }


update msg m =
    case msg of
        Refresh s ->
            ( { m | snapshot = s }, Cmd.none )

        Select name ->
            ( { m | page = name }, command ( "navigate", name ) )

        Invoke action key ->
            ( m, command ( action, key ) )

        Change key apply ->
            ( { m | filters = Dict.update key (Maybe.withDefault emptyFilter >> apply >> Just) m.filters }, Cmd.none )

        Toggle ->
            ( { m | collapsed = not m.collapsed }, Cmd.none )


act caption kind key =
    button [ onClick (Invoke kind key) ] [ text caption ]


view m =
    let
        s =
            m.snapshot

        group title links =
            div [ class "nav-group" ]
                (span [] [ text title ]
                    :: List.map
                        (\( icon, name ) ->
                            button
                                [ classList [ ( "active", m.page == name ) ]
                                , onClick (Select name)
                                , if m.collapsed then
                                    attribute "aria-label" name

                                  else
                                    attribute "data-nav" name
                                , Html.Attributes.title name
                                ]
                                [ span [ attribute "aria-hidden" "true" ] [ text icon ]
                                , span [] [ text name ]
                                , if name == "Approvals" && s.waiting > 0 then
                                    b [] [ text (" " ++ String.fromInt s.waiting) ]

                                  else
                                    text ""
                                ]
                        )
                        links
                )

        metric caption val dest =
            button [ onClick (Select dest) ] [ span [] [ text caption ], strong [] [ text val ] ]

        grid name =
            case List.head (List.filter (\g -> g.name == name) s.grids) of
                Just g ->
                    Grid.view
                        { invoke = Invoke
                        , change = Change
                        , numeric = [ "Amount", "Debits", "Credits", "Balance", "Running balance" ]
                        , pending = (==) "Awaiting review"
                        }
                        m
                        g

                Nothing ->
                    p [] [ text "Waiting for a current ledger snapshot." ]

        jump name dest =
            button [ class "link", onClick (Select dest) ] [ text name ]

        heading caption dest =
            div [ class "spread" ] [ h2 [] [ text caption ], jump "View all →" dest ]

        info =
            p [ class "stamp" ] [ text (s.observation ++ "  ·  " ++ s.stamp) ]

        body =
            case m.page of
                "Overview" ->
                    [ div [ class "metrics" ]
                        [ metric "Available balance" s.balance "Accounts"
                        , metric "Awaiting review" (String.fromInt s.waiting) "Approvals"
                        , metric "Settled" (String.fromInt s.settled) "Settled transfers"
                        ]
                    , info
                    , heading "Recent transfers" "Transfers"
                    , grid "Transfers"
                    , heading "Accounts" "Accounts"
                    , grid "Accounts"
                    ]

                "Approvals" ->
                    [ p [] [ text "Check the postings and instruction seal before confirming a decision." ], grid "Approvals", h2 [] [ text "Recent decisions" ], grid "Decisions" ]

                "Trial balance" ->
                    [ info, h2 [] [ text s.trial ], grid "Trial balance" ]

                "Reconciliation" ->
                    [ info, act "Check ledger" "check" "", h2 [] [ text "Snapshot checks" ], grid "Reconciliation", h2 [] [ text "Check history" ], grid "Checks" ]

                "Evidence" ->
                    [ info, p [] [ text "Local comparison only · Independent qualification outstanding" ], grid "Evidence" ]

                "Settings" ->
                    [ h2 [] [ text "Access and identity" ], act "Identity provider" "admin" "", grid "Members", h2 [] [ text "Ledger configuration" ], act "Register an account" "chart" "" ]

                "Accounts" ->
                    [ info, grid "Accounts", h2 [] [ text "Chart of accounts" ], grid "Chart" ]

                _ ->
                    [ info, grid m.page ]
    in
    if s.standalone then
        grid s.start

    else
        div [ classList [ ( "shell", True ), ( "small-nav", m.collapsed ) ] ]
            [ div [ class "rail" ]
                [ button [ onClick Toggle, attribute "aria-label" "Toggle navigation", class "nav-toggle" ] [ text "☰" ]
                , group "Ledger" [ ( "⌂", "Overview" ), ( "▤", "Accounts" ), ( "⇄", "Transfers" ), ( "◎", "Approvals" ) ]
                , group "Assurance" [ ( "▥", "Trial balance" ), ( "◇", "Reconciliation" ), ( "▧", "Evidence" ) ]
                , group "Workspace"
                    ([ ( "⚿", "Policies" ) ]
                        ++ (if s.admin then
                                [ ( "⚙", "Settings" ) ]

                            else
                                []
                           )
                    )
                , act ("Inbox · " ++ String.fromInt s.notice) "inbox" ""
                , act "Pair viewer" "pair" ""
                ]
            , div [ class "canvas" ]
                ([ div [ class "spread headline" ]
                    [ div []
                        [ h1 []
                            [ text
                                (if m.page == "Overview" then
                                    "Ledger overview"

                                 else
                                    m.page
                                )
                            ]
                        , div [ class "eyebrow" ] [ text (s.label ++ "  /  " ++ s.role) ]
                        ]
                    , if s.maker && s.enabled then
                        button [ class "primary", id "new", onClick (Invoke "new" "") ] [ text "New transfer →" ]

                      else
                        text ""
                    ]
                 , if not s.enabled then
                    p [] [ text "Transfers paused. Two administrators must activate the connection." ]

                   else
                    text ""
                 , if m.page == "Policies" then
                    div [ class "policy" ] [ h2 [] [ text "Rolling 24-hour limit" ], p [] [ text s.used ], act "Simulate transfer" "simulate" "" ]

                   else
                    text ""
                 ]
                    ++ body
                )
            ]
