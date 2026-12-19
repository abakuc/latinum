port module Workspace exposing (main)

import Browser
import Dict exposing (Dict)
import Html exposing (..)
import Html.Attributes exposing (..)
import Html.Events exposing (onClick, onInput)



-- Values crossing these ports are presentation data only. The server validates
-- every action against its own ledger, session, seal and approval generation.


type alias Row =
    { key : String, day : String, cells : List String, status : String, search : String }


type alias Grid =
    { name : String, action : String, headings : List String, dated : Bool, rows : List Row }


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


type alias Filter =
    { query : String, from : String, until : String, status : String, size : Int, page : Int }


type alias Model =
    { snapshot : Snapshot, page : String, filters : Dict String Filter, collapsed : Bool }


type Msg
    = Select String
    | Invoke String String
    | Change String (Filter -> Filter)
    | Refresh Snapshot
    | Toggle


emptyFilter =
    Filter "" "" "" "" 5 1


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


choice chosen opt =
    option [ value opt, selected (chosen == opt) ] [ text opt ]


visible filter row =
    (filter.status == "" || row.status == filter.status)
        && (filter.from == "" || row.day >= filter.from)
        && (filter.until == "" || row.day <= filter.until)
        && String.contains (String.toLower (String.trim filter.query)) (String.toLower row.search)


gridView m g =
    let
        s =
            m.snapshot

        f =
            Maybe.withDefault emptyFilter (Dict.get g.name m.filters)

        change edit =
            Change g.name (edit >> (\filter -> { filter | page = 1 }))

        count =
            String.fromInt

        reversed =
            f.from /= "" && f.until /= "" && f.from > f.until

        rows =
            List.filter (visible f) g.rows

        total =
            List.length rows

        pages =
            Basics.max 1 ((total + f.size - 1) // f.size)

        current =
            Basics.min pages f.page

        offset =
            (current - 1) * f.size

        move caption delta blocked =
            button [ disabled blocked, onClick (Change g.name (\latest -> { latest | page = current + delta })) ] [ text caption ]

        field caption kind currentValue setter =
            label [] [ text caption, input [ type_ kind, value currentValue, onInput (setter >> change) ] [] ]

        dates =
            if g.dated then
                [ field "From (UTC)" "date" f.from (\x latest -> { latest | from = x })
                , field "Through (UTC)" "date" f.until (\x latest -> { latest | until = x })
                , label []
                    [ text "Date range"
                    , select
                        [ onInput
                            (\x ->
                                change
                                    (\latest ->
                                        { latest
                                            | from = x
                                            , until =
                                                if x == "" then
                                                    ""

                                                else
                                                    s.today
                                        }
                                    )
                            )
                        ]
                        (option [ value "", selected (f.from == "" && f.until == "") ] [ text "All dates" ]
                            :: option [ disabled True, selected ((f.from /= "" || f.until /= "") && (not (List.member f.from [ s.today, s.week, s.month ]) || f.until /= s.today)) ] [ text "Custom" ]
                            :: List.map (\( k, v ) -> option [ value k, selected (f.from == k && f.until == s.today) ] [ text v ])
                                [ ( s.today, "Today" ), ( s.week, "Last 7 days" ), ( s.month, "Last 30 days" ) ]
                        )
                    ]
                ]

            else
                []

        statuses =
            List.foldl
                (\r xs ->
                    if r.status == "" || List.member r.status xs then
                        xs

                    else
                        r.status :: xs
                )
                []
                g.rows

        statusChoices =
            if List.isEmpty statuses && f.status == "" then
                []

            else
                [ label []
                    [ text "Status"
                    , select [ onInput (\x -> change (\latest -> { latest | status = x })) ]
                        (option [ value "", selected (f.status == "") ] [ text "All statuses" ]
                            :: List.map (choice f.status)
                                (if f.status /= "" && not (List.member f.status statuses) then
                                    f.status :: statuses

                                 else
                                    statuses
                                )
                        )
                    ]
                ]

        cell row i content =
            td [ classList [ ( "numeric", List.member (List.head (List.drop i g.headings) |> Maybe.withDefault "") [ "Amount", "Debits", "Credits", "Balance", "Running balance" ] ) ] ]
                [ if i == 0 && g.action /= "" && row.key /= "" then
                    button [ class "row-link", onClick (Invoke g.action row.key) ] [ strong [] [ text content ] ]

                  else if row.status /= "" && row.status == content then
                    span [ classList [ ( "pill", True ), ( "pending", content == "Awaiting review" ) ] ] [ text content ]

                  else
                    text content
                ]

        rowView row =
            tr [] (List.indexedMap (cell row) row.cells)
    in
    div [ class "grid-block", attribute "data-grid" g.name ]
        [ div [ class "tools" ]
            ([ field "Search" "search" f.query (\x latest -> { latest | query = x }) ]
                ++ dates
                ++ statusChoices
                ++ [ button [ onClick (change (\latest -> { emptyFilter | size = latest.size })) ] [ text "Clear" ] ]
            )
        , if reversed then
            p [ attribute "role" "alert" ] [ text "The start date must be on or before the end date." ]

          else
            text ""
        , div [ class "grid-scroll", tabindex 0, attribute "role" "region", attribute "aria-label" g.name ]
            [ table [ attribute "aria-label" g.name ]
                [ thead [] [ tr [] (List.map (\h -> th [ attribute "scope" "col" ] [ text h ]) g.headings) ]
                , tbody [] (List.map rowView (List.take f.size (List.drop offset rows)))
                ]
            ]
        , if total == 0 then
            p [ class "empty" ] [ text "No matching records" ]

          else
            text ""
        , div [ class "paging" ]
            [ label [] [ text "Rows", select [ onInput (\x -> change (\latest -> { latest | size = Maybe.withDefault 5 (String.toInt x) })) ] (List.map (choice (count f.size)) [ "5", "10", "25", "50" ]) ]
            , span [ attribute "aria-live" "polite" ]
                [ text
                    (count total
                        ++ (if total == 1 then
                                " record"

                            else
                                " records"
                           )
                    )
                ]
            , move "Prev" -1 (current <= 1)
            , span [] [ text ("Page " ++ count current ++ " of " ++ count pages) ]
            , move "Next" 1 (current >= pages)
            ]
        ]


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
                    gridView m g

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
                        [ metric "Escrow balance" s.balance "Accounts"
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
